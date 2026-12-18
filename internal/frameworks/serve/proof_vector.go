//go:build frameworksproof

package serve

import "danny.vn/trachuan/internal/embedding"

func ValidateProofVector(v embedding.Vector, r embedding.Recipe) error {
	return validateVector(v, r)
}
