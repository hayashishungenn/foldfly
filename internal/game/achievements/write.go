package achievements

import "foldfly/internal/game"

// CollectFrom aggregates observable state through an injected Storage. With
// no explicit key list it uses the store's KeyLister capability when present;
// bridges that cannot enumerate keys must pass the list explicitly.
//
// Achievements are pure and idempotent: this path performs no writes and
// never promotes an archived generation into the current context.
func CollectFrom(store game.Storage, keys []string) (AchievementContext, CollectInfo) {
	if store == nil {
		return Collect(nil, keys)
	}
	return Collect(store.Get, game.StorageKeys(store, keys))
}
