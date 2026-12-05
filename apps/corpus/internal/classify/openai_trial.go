package classify

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"

	"danny.vn/trachuan/apps/corpus/internal/openaibatch"
)

const OpenAITrialMaxMicroUSD = 40_000_000
const openAITrialFullMaxMicroUSD = 175_000_000

func OpenAITrialMaxCap(unseeded bool) int64 {
	if unseeded {
		return openAITrialFullMaxMicroUSD
	}
	return OpenAITrialMaxMicroUSD
}

type OpenAITrialOptions struct {
	Country, Release, LabelsHash, Out   string
	ExpectedFamiliesHash                string
	Selection                           string
	SelectedDocuments, SelectedArticles int
	Recipe                              Recipe
	CapMicroUSD                         int64
	DryRun                              bool
	Unseeded                            bool
	Progress                            io.Writer
}

type OpenAITrialSummary struct {
	SelectedDocuments  int   `json:"selected_documents,omitempty"`
	SelectedArticles   int   `json:"selected_articles,omitempty"`
	Requests           int   `json:"requests"`
	CountedInputTokens int64 `json:"counted_input_tokens"`
	ReserveMicroUSD    int64 `json:"reserve_micro_usd"`
	SiblingMicroUSD    int64 `json:"sibling_micro_usd"`
}

type OpenAITrialClient struct {
	*openaibatch.Client
	credential []byte
}

func NewOpenAITrialClient(key, project string, transport http.RoundTripper) *OpenAITrialClient {
	if transport == nil {
		protocols := new(http.Protocols)
		protocols.SetHTTP1(true)
		transport = &http.Transport{DisableCompression: true, Protocols: protocols, MaxIdleConnsPerHost: 8}
	}
	return &OpenAITrialClient{openaibatch.NewClient(key, project, transport), []byte(key)}
}

type openAITrial struct {
	o            OpenAITrialOptions
	client       *OpenAITrialClient
	state        openAITrialState
	counts       map[string]int64
	input        []byte
	parts        []openAITrialItem
	result       Submission
	nodes        []Node
	countMu      sync.Mutex
	countPending map[string]*trialCountPending
}

type openAITrialItem struct {
	openaibatch.Item
	Index int
	Count int64
}

func RunOpenAIDocumentTrial(ctx context.Context, o OpenAITrialOptions, client *OpenAITrialClient, docs []Document, menu []Family) (OpenAITrialSummary, error) {
	return runOpenAITrial(ctx, "document", o, client, func(t *openAITrial) error {
		selection := DocumentSelection{LabelsHash: o.LabelsHash}
		for _, doc := range docs {
			selection.DocumentKeys = append(selection.DocumentKeys, doc.Key)
		}
		if err := selection.validate(); err != nil {
			return err
		}
		t.result.Families = menu
		bodies := make([][]byte, len(docs))
		counts := make([]int64, len(docs))
		if err := parallelTrialCounts(ctx, len(docs), func(ctx context.Context, i int) error {
			body, countBody, err := BuildOpenAIDocumentRequest(o.Recipe, docs[i], menu)
			if err != nil {
				return err
			}
			counts[i], err = t.count(ctx, body, countBody)
			bodies[i] = body
			return err
		}); err != nil {
			return err
		}
		for i, doc := range docs {
			body, n := bodies[i], counts[i]
			item := Item{Key: doc.Key, RequestHash: openAICountKey(body), InputTokens: n, Local: n > o.Recipe.InputBound}
			if i == 0 {
				item.Selection = &selection
			}
			t.result.Items = append(t.result.Items, item)
			t.result.Results[doc.Key] = Validate("", "", o.Recipe.F, menu)
			if !item.Local {
				t.parts = append(t.parts, openAITrialItem{openaibatch.Item{ID: strconv.Itoa(i), Body: body}, i, n})
			}
		}
		return nil
	})
}

const openAITrialCountConcurrency = 8

func parallelTrialCounts(ctx context.Context, total int, work func(context.Context, int) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs := make(chan int)
	var wg sync.WaitGroup
	var once sync.Once
	var firstErr error
	for range min(total, openAITrialCountConcurrency) {
		wg.Go(func() {
			for i := range jobs {
				if err := work(ctx, i); err != nil {
					once.Do(func() { firstErr = err; cancel() })
					return
				}
			}
		})
	}
feed:
	for i := range total {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	return ctx.Err()
}

func runOpenAITrial(ctx context.Context, stage string, o OpenAITrialOptions, client *OpenAITrialClient, plan func(*openAITrial) error) (OpenAITrialSummary, error) {
	var summary OpenAITrialSummary
	if o.Out == "" || o.Country == "" || o.Release == "" || !validKey(o.LabelsHash) || o.CapMicroUSD < 1 || o.CapMicroUSD > OpenAITrialMaxCap(o.Unseeded) || client == nil || client.Client == nil || len(client.credential) == 0 || (o.Recipe.Article != nil) != (stage == "article") {
		return summary, fmt.Errorf("invalid OpenAI trial options or cap")
	}
	if _, err := openAIRecipe(o.Recipe); err != nil {
		return summary, err
	}
	t := openAITrial{o: o, client: client, result: Submission{Country: o.Country, Release: o.Release, Recipe: o.Recipe, Results: map[string]Outcome{}}}
	unlock, err := t.open(stage)
	if err != nil {
		return summary, err
	}
	defer unlock()
	if t.state.Phase != trialPreparing {
		return t.resume(ctx)
	}
	if err = plan(&t); err != nil {
		return summary, err
	}
	if summary, err = t.prepare(); err != nil || o.DryRun {
		return summary, err
	}
	return summary, t.execute(ctx)
}

func (t *openAITrial) execute(ctx context.Context) error {
	if len(t.parts) == 0 {
		return t.finish(openAITrialCost{Items: []openAITrialCostItem{}, Unpriced: []string{}, Complete: true})
	}
	return t.runBatch(ctx)
}

func (t *openAITrial) prepare() (OpenAITrialSummary, error) {
	summary := OpenAITrialSummary{Requests: len(t.parts)}
	items := make([]openaibatch.Item, 0, len(t.parts))
	for _, part := range t.parts {
		reserve, err := t.o.Recipe.reserve(t.state.PriceVersion, part.Count)
		if err != nil {
			return summary, err
		}
		summary.CountedInputTokens += part.Count
		summary.ReserveMicroUSD += reserve
		items = append(items, part.Item)
	}
	if len(items) != 0 {
		var err error
		t.input, err = openaibatch.Encode(items)
		if err != nil {
			return summary, err
		}
	}
	if err := t.admit(&summary); err != nil {
		return summary, err
	}
	return summary, nil
}
