package parse

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"math"
)

type cisGridBlock struct{ origin, count, next int }

func cisGridInventory(headings []cisBodyHeading, expected string) bool {
	sum := sha256.New()
	blocks := make(map[[2]int]cisGridBlock)
	page, index := 0, -1
	for _, heading := range headings {
		for _, line := range heading.lines {
			if line.kind != cisLiteral || line.style.isolated {
				continue
			}
			grid := line.grid
			if grid == nil || line.layout == nil || line.page < 1 || line.page < page || line.page == page && line.layout.physical <= index || len(line.fragments) == 0 || len(grid.words) == 0 || len(grid.words) != len(line.words) || grid.origin < 0 || grid.origin > 2 {
				return false
			}
			page, index = line.page, line.layout.physical
			pos := 0
			for _, fragment := range line.fragments {
				key := [2]int{page, fragment.block}
				block, exists := blocks[key]
				if !exists {
					block = cisGridBlock{origin: grid.origin, count: fragment.count}
				}
				if block.origin != grid.origin || block.count != fragment.count || fragment.index != block.next || fragment.index >= block.count || fragment.words <= 0 || fragment.words > len(grid.words)-pos {
					return false
				}
				block.next++
				blocks[key] = block
				for j := 0; j < fragment.words; j++ {
					w := grid.words[pos]
					var buf [32]byte
					for k, v := range [...]int{page, index, fragment.block, fragment.index, j, grid.origin, w.column, w.offset} {
						if v < 0 || uint64(v) > math.MaxUint32 {
							return false
						}
						binary.BigEndian.PutUint32(buf[k*4:], uint32(v))
					}
					_, _ = sum.Write(buf[:])
					pos++
				}
			}
			if pos != len(grid.words) {
				return false
			}
		}
	}
	for _, block := range blocks {
		if block.next != block.count {
			return false
		}
	}
	return hex.EncodeToString(sum.Sum(nil)) == expected
}
