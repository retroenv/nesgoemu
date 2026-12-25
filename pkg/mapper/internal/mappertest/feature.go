package mappertest

import "github.com/retroenv/nesgoemu/pkg/feature"

// FeatureUsed reports whether the inventory marks the feature as used.
func FeatureUsed(user feature.User, id feature.ID) bool {
	for _, usage := range user.Features() {
		if usage.ID == id {
			return usage.Used
		}
	}

	return false
}
