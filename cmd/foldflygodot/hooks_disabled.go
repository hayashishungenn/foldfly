//go:build !foldfly_testhooks

package main

import "fmt"

// Production/default build: test hooks stay registered for ABI/schema
// compatibility but always refuse and never touch disk/clock, regardless of
// environment variables. Test harnesses must build with
// `-tags foldfly_testhooks` (make godot-bridge-test-macos).
func (b *FoldFlyBridge) StoreSetFault(stage string) string {
	return b.guard(func() string {
		return jsonError(fmt.Errorf("测试故障钩子在正式构建中不可用 (FOLDFLY_CLEAN_BRIDGE)"))
	})
}

func (b *FoldFlyBridge) SessionSetClock(rfc3339 string) string {
	return b.guard(func() string {
		return jsonError(fmt.Errorf("测试时钟钩子在正式构建中不可用 (FOLDFLY_CLEAN_BRIDGE)"))
	})
}
