package serve

func (e *Engine) QueryRecipeHash() string {
	return e.dense.Query.Hash()
}
