package extract

import "fmt"

type componentMemberBudget struct {
	limit int64
	used  int64
}

func (b *componentMemberBudget) reserve(size int64) error {
	if size < 0 || size > b.limit-b.used {
		return fmt.Errorf("component member exceeds limit")
	}
	b.used += size
	return nil
}

func (b *componentMemberBudget) addJSON(value any, punctuation int64) error {
	if err := b.reserve(punctuation); err != nil {
		return err
	}
	size, err := componentJSONSize(value, b.limit-b.used)
	if err != nil {
		return err
	}
	return b.reserve(size)
}

func (b *componentMemberBudget) replaceJSON(old, value any) error {
	oldSize, err := componentJSONSize(old, b.limit)
	if err != nil {
		return err
	}
	newSize, err := componentJSONSize(value, b.limit)
	if err != nil {
		return err
	}
	if newSize > oldSize {
		return b.reserve(newSize - oldSize)
	}
	b.used -= oldSize - newSize
	return nil
}

func (b *componentMemberBudget) addMapEntry(key string, value any, comma bool) error {
	punctuation := int64(1)
	if comma {
		punctuation++
	}
	if err := b.addJSON(key, punctuation); err != nil {
		return err
	}
	return b.addJSON(value, 0)
}
