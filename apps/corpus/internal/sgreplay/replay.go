package sgreplay

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
)

type ErrorKind string

func (e ErrorKind) Error() string { return string(e) }

const (
	ErrInput   ErrorKind = "invalid input"
	ErrChanged ErrorKind = "input changed"
)

type Mode struct {
	ElapsedSeconds float64 `json:"elapsed_seconds"`
	Files          int     `json:"files"`
	UniqueDigests  int     `json:"unique_digests"`
	SourceReads    int     `json:"source_reads"`
	SourceBytes    int64   `json:"source_bytes"`
	CacheReads     int     `json:"cache_reads"`
	CacheBytes     int64   `json:"cache_bytes"`
	Digest         string  `json:"digest"`
}
type Report struct {
	Offline             bool    `json:"offline"`
	InventorySeconds    float64 `json:"inventory_seconds"`
	VerificationSeconds float64 `json:"verification_seconds"`
	Cold                Mode    `json:"cold_a"`
	Warm                Mode    `json:"warm_a"`
	Incremental         Mode    `json:"incremental_b"`
	Clean               Mode    `json:"clean_b"`
}

type work struct {
	page  page
	hit   bool
	miss  bool
	slots []int
}
type result struct {
	job           work
	source, cache int64
	cacheReads    int
	hash          string
	err           error
}

func digest(pages []page) string {
	h := sha256.New()
	enc := json.NewEncoder(h)
	for _, p := range pages {
		_ = enc.Encode([]any{p.name, p.size, p.hash})
	}
	return hex.EncodeToString(h.Sum(nil))
}

type cacheStore interface {
	Put(context.Context, []byte) (sgcache.Ref, error)
	Read(context.Context, sgcache.Ref) ([]byte, error)
}

func run(ctx context.Context, inv inventory, prior map[string]page, store cacheStore, workers int) (Mode, error) {
	start := time.Now()
	mode := Mode{Files: len(inv.pages)}
	jobs := make([]work, 0, len(inv.pages))
	grouped := make(map[string]int)
	for slot, p := range inv.pages {
		old, ok := prior[p.name]
		hit := ok && old == p
		index, exists := grouped[p.hash]
		if !exists {
			index = len(jobs)
			grouped[p.hash] = index
			jobs = append(jobs, work{page: p})
		}
		job := &jobs[index]
		job.slots = append(job.slots, slot)
		job.hit = job.hit || hit
		if !hit {
			job.miss = true
			job.page = p
		}
	}
	mode.UniqueDigests = len(jobs)
	fd, err := openDirectory(inv.dir)
	if err != nil {
		return Mode{}, err
	}
	defer func() { _ = os.NewFile(uintptr(fd), inv.dir).Close() }()
	queue := make(chan work)
	results := make(chan result, len(jobs))
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range queue {
				p := job.page
				ref := sgcache.Ref{SHA256: p.hash, Size: p.size}
				r := result{job: job}
				var cached []byte
				if job.hit && !job.miss {
					r.cacheReads++
					cached, r.err = store.Read(ctx, ref)
					if errors.Is(r.err, os.ErrNotExist) {
						job.hit = false
						job.miss = true
						r.job = job
						r.err = nil
					}
				}
				if job.miss && r.err == nil {
					var body []byte
					body, r.err = readPage(ctx, fd, p.name)
					if r.err == nil {
						sum := sha256.Sum256(body)
						if int64(len(body)) != p.size || hex.EncodeToString(sum[:]) != p.hash {
							r.err = fmt.Errorf("page changed: %w", ErrChanged)
						}
					}
					if r.err == nil {
						r.source = int64(len(body))
						var actual sgcache.Ref
						actual, r.err = store.Put(ctx, body)
						if r.err == nil && actual != ref {
							r.err = fmt.Errorf("cache reference mismatch")
						}
					}
				}
				if r.err == nil && (!job.hit || job.miss) {
					r.cacheReads++
					cached, r.err = store.Read(ctx, ref)
				}
				if r.err == nil {
					r.cache = int64(len(cached))
					sum := sha256.Sum256(cached)
					r.hash = hex.EncodeToString(sum[:])
				}
				results <- r
			}
		}()
	}
	go func() {
		for _, job := range jobs {
			queue <- job
		}
		close(queue)
		wg.Wait()
		close(results)
	}()
	actual := make([]page, len(inv.pages))
	seen := make([]bool, len(inv.pages))
	for r := range results {
		if r.err != nil {
			if err == nil {
				err = r.err
			}
			continue
		}
		mode.SourceBytes += r.source
		mode.CacheBytes += r.cache
		mode.CacheReads += r.cacheReads
		if r.job.miss {
			mode.SourceReads++
		}
		for _, slot := range r.job.slots {
			actual[slot] = page{inv.pages[slot].name, r.cache, r.hash}
			seen[slot] = true
		}
	}
	if err != nil {
		return Mode{}, err
	}
	for i, p := range actual {
		if !seen[i] || p != inv.pages[i] {
			return Mode{}, fmt.Errorf("incomplete or changed output")
		}
	}
	mode.Digest = digest(actual)
	mode.ElapsedSeconds = time.Since(start).Seconds()
	return mode, nil
}

func Replay(ctx context.Context, before, after string, workers int) (result Report, retErr error) {
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	if workers < 1 || workers > 16 {
		return Report{}, fmt.Errorf("invalid workers: %w", ErrInput)
	}
	inventoryStart := time.Now()
	a, err := freeze(ctx, before)
	if err != nil {
		return Report{}, fmt.Errorf("before inventory: %w", errors.Join(ErrInput, err))
	}
	b, err := freeze(ctx, after)
	if err != nil {
		return Report{}, fmt.Errorf("after inventory: %w", errors.Join(ErrInput, err))
	}
	inventorySeconds := time.Since(inventoryStart).Seconds()
	temp, err := os.MkdirTemp("", "sg-replay-")
	if err != nil {
		return Report{}, fmt.Errorf("create trial: %w", err)
	}
	defer func() {
		if cleanupErr := os.RemoveAll(temp); cleanupErr != nil {
			result = Report{}
			retErr = fmt.Errorf("remove trial: %w", cleanupErr)
		}
	}()
	dir, err := filepath.EvalSymlinks(temp)
	if err != nil {
		return Report{}, fmt.Errorf("resolve trial: %w", err)
	}
	root := filepath.Join(dir, "sso-v1")
	if err = os.Mkdir(root, 0700); err != nil {
		return Report{}, fmt.Errorf("create root: %w", err)
	}
	store, err := sgcache.Open(root, "trials", "shared")
	if err != nil {
		return Report{}, err
	}
	clean, err := sgcache.Open(root, "trials", "clean")
	if err != nil {
		return Report{}, err
	}
	prior := make(map[string]page, len(a.pages))
	for _, p := range a.pages {
		prior[p.name] = p
	}
	report := Report{Offline: true, InventorySeconds: inventorySeconds}
	if report.Cold, err = run(ctx, a, nil, store, workers); err != nil {
		return Report{}, err
	}
	if report.Warm, err = run(ctx, a, prior, store, workers); err != nil {
		return Report{}, err
	}
	if report.Incremental, err = run(ctx, b, prior, store, workers); err != nil {
		return Report{}, err
	}
	if report.Clean, err = run(ctx, b, nil, clean, workers); err != nil {
		return Report{}, err
	}
	verificationStart := time.Now()
	if err = a.verify(ctx); err != nil {
		return Report{}, fmt.Errorf("verify before: %w", errors.Join(ErrChanged, err))
	}
	if err = b.verify(ctx); err != nil {
		return Report{}, fmt.Errorf("verify after: %w", errors.Join(ErrChanged, err))
	}
	report.VerificationSeconds = time.Since(verificationStart).Seconds()
	if report.Cold.Digest != report.Warm.Digest || report.Incremental.Digest != report.Clean.Digest {
		return Report{}, fmt.Errorf("replay mismatch")
	}
	return report, nil
}
