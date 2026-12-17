package build

import (
	"context"
	"fmt"
	"io"
)

func verifyPreparedStep(ctx context.Context, base, step string, request DatabaseRequest, out io.Writer, embedder Embedder, plan stepPlan) error {
	options, target, inputs, parseInputs, r := plan.options, plan.target, plan.inputs, plan.parseInputs, plan.recipe
	var err error
	switch step {
	case "snapshot":
		err = validateExistingSnapshot(ctx, parseInputs, r, inputs, options)
	case "relate":
		err = validateExistingRelate(ctx, parseInputs, base, inputs)
	default:
		err = options.state.validateStep(base, step, r, inputs)
	}
	if err != nil {
		return err
	}
	if step == "snapshot" && options.state != nil {
		classifyOutput(out, parseInputs.registry)
		options.state.snapshotManifest = append([]byte(nil), parseInputs.manifestData...)
		if _, captureErr := options.state.captureBytes(base, step, parseInputs.manifestData); captureErr != nil {
			return captureErr
		}
	}
	if step == "embed" {
		if err = validateEmbeddings(ctx, base, target, embedder, *inputs["chunk/manifest.json"], false, parseInputs); err != nil {
			return err
		}
	}
	if step == "build" {
		if err = validateBuild(base, parseInputs, r); err != nil {
			return err
		}
	}
	if step == "evaluate" {
		if err = validateStoredEvaluation(ctx, base, request.Rel, parseInputs); err != nil {
			return err
		}
	}
	if _, err = fmt.Fprintf(out, "%s skipped\n", step); err != nil {
		return hide("write progress", err)
	}
	return nil
}

func verifyStep(ctx context.Context, base, step string, request DatabaseRequest, out io.Writer, embedder Embedder, options RunOptions) error {
	plan, err := prepareStep(ctx, base, step, embedder, options)
	if err != nil {
		return err
	}
	if !plan.exists {
		return fmt.Errorf("step is not sealed")
	}
	return verifyPreparedStep(ctx, base, step, request, out, embedder, plan)
}
