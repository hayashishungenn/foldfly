//go:build foldfly_testhooks

package main

/*
#include <stdlib.h>
*/
import "C"

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"foldfly/internal/platform/desktopstore"
)

var envReadMu sync.Mutex

// faultInjectionEnabled reads the gate through libc so a test harness that
// sets the variable in-process (Godot OS.set_environment → setenv) is seen.
// This file is compiled ONLY with `-tags foldfly_testhooks`; production builds
// use hooks_disabled.go where the test hooks always refuse.
// Calls are serialized by envReadMu inside the bridge; host tests must still
// avoid mutating process environment concurrently with bridge calls.
func faultInjectionEnabled() bool {
	envReadMu.Lock()
	defer envReadMu.Unlock()
	key := C.CString("FOLDFLY_ALLOW_FAULT_INJECTION")
	defer C.free(unsafe.Pointer(key))
	return C.GoString(C.getenv(key)) == "1"
}

// StoreSetFault installs or clears a test-only fault hook on the open store.
func (b *FoldFlyBridge) StoreSetFault(stage string) string {
	return b.guard(func() string {
		if !faultInjectionEnabled() {
			return jsonError(fmt.Errorf("故障注入未启用（需要 FOLDFLY_ALLOW_FAULT_INJECTION=1）"))
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.store == nil {
			return jsonError(fmt.Errorf("存档存储尚未打开"))
		}
		switch stage {
		case "":
			b.store.SetHook(nil)
		case "post_publish_corrupt":
			dir := b.store.Dir()
			b.store.SetHook(func(got string) error {
				if got == "post_publish" {
					return os.WriteFile(filepath.Join(dir, desktopstore.SaveName), []byte("{corrupted-by-post_publish-hook"), 0o600)
				}
				return nil
			})
		default:
			want := map[string]bool{}
			for _, part := range strings.Split(stage, "+") {
				if part != "" {
					want[part] = true
				}
			}
			if len(want) == 0 {
				return jsonError(fmt.Errorf("故障注入 stage 无效（空操作）: %q", stage))
			}
			b.store.SetHook(func(got string) error {
				if want[got] {
					return fmt.Errorf("injected-%s", got)
				}
				return nil
			})
		}
		return jsonString(struct {
			OK    bool   `json:"ok"`
			Stage string `json:"stage"`
		}{OK: true, Stage: stage})
	})
}

// SessionSetClock installs a deterministic UTC clock on the session for
// tests (daily date switching, cross-midnight settlement, timestamps).
func (b *FoldFlyBridge) SessionSetClock(rfc3339 string) string {
	return b.guard(func() string {
		if !faultInjectionEnabled() {
			return jsonError(fmt.Errorf("测试时钟未启用（需要 FOLDFLY_ALLOW_FAULT_INJECTION=1）"))
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.session == nil {
			return jsonError(fmt.Errorf("尚未创建桌面会话"))
		}
		if rfc3339 == "" {
			b.session.SetClock(func() time.Time { return time.Now().UTC() })
			return jsonString(struct {
				OK  bool   `json:"ok"`
				Now string `json:"now"`
			}{OK: true, Now: time.Now().UTC().Format(time.RFC3339Nano)})
		}
		t, err := time.Parse(time.RFC3339Nano, rfc3339)
		if err != nil {
			return jsonError(fmt.Errorf("测试时钟格式无效: %w", err))
		}
		fixed := t.UTC()
		b.session.SetClock(func() time.Time { return fixed })
		return jsonString(struct {
			OK  bool   `json:"ok"`
			Now string `json:"now"`
		}{OK: true, Now: fixed.Format(time.RFC3339Nano)})
	})
}
