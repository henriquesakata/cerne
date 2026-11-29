package app

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/henriquesakata/cerne/internal/ask"
	"github.com/henriquesakata/cerne/internal/llm"
	"github.com/henriquesakata/cerne/internal/project"
)

// errEmbedModelUnset is the cause `cerne ask` reports when ask.semantic is on
// but no embedding model is chosen.
var errEmbedModelUnset = errors.New("ask.embed_model is not set")

// askEmbedTimeout bounds one embeddings request; the ask's budget bounds the whole run.
const askEmbedTimeout = 60 * time.Second

// askEmbedBudget is how long one ask may spend completing the vector cache.
const askEmbedBudget = 20 * time.Second

// AskRetrieveOptions are the options `cerne ask` and /api/ask retrieve with
// (F-0532): whole passages always, and the embedder only when a human turned
// ask.semantic on — with it off nothing leaves the machine. Messages about a
// semantic search that could not run go to warn.
func AskRetrieveOptions(projDir, projectID string, warn io.Writer) ask.RetrieveOptions {
	opts := ask.RetrieveOptions{Passages: true, Warn: warn}
	if !project.AskSemantic(projDir) {
		return opts
	}
	vecPath, err := project.VectorsPath(projectID)
	if err != nil {
		return opts
	}
	url, model := project.AskEmbed(projDir)
	opts.Model, opts.VecPath, opts.Budget = model, vecPath, askEmbedBudget
	if model == "" {
		opts.Embed = func(context.Context, []string) ([][]float32, error) { return nil, errEmbedModelUnset }
		return opts
	}
	opts.Embed = llm.NewOllamaEmbedder(url, model, askEmbedTimeout).Embed
	return opts
}
