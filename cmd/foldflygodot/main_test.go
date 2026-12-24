package main

import (
	"testing"

	"foldfly/internal/platform/desktopstore"
)

func goodRecoverResult(entries map[string]string) desktopstore.RecoverResult {
	digest := digestOfEntries(entries)
	rawMain := "main-sha"
	return desktopstore.RecoverResult{
		OK: true, Recovered: true, MatchesPending: true,
		Entries: entries, EntriesDigest: digest,
		ExpectedEntriesDigest: digest, ExpectedMainSHA256: rawMain,
		MainSHA256: rawMain, BackupSHA256: "backup-sha",
		NeedsRecovery: false, Frozen: false,
		Notice: "自检通过",
	}
}

// Stage 6 P2-2: both recovery-outcome mappings must be defensively consistent
// and never report recovered/confirmed from incomplete or contradictory Store
// results.
func TestPersistOutcomeFromRecoverDefensive(t *testing.T) {
	entries := map[string]string{"a": "1"}
	digest := digestOfEntries(entries)
	good := goodRecoverResult(entries)
	if out := persistOutcomeFromRecover(good); out.Status != "recovered" || !out.OK || !out.Recovered || !out.Confirmed {
		t.Fatalf("valid recover result should map recovered: %+v", out)
	}
	cases := []struct {
		name string
		mod  func(r *desktopstore.RecoverResult)
	}{
		{"matches_pending_false", func(r *desktopstore.RecoverResult) { r.MatchesPending = false }},
		{"expected_main_sha_empty", func(r *desktopstore.RecoverResult) { r.ExpectedMainSHA256 = "" }},
		{"expected_entries_digest_empty", func(r *desktopstore.RecoverResult) { r.ExpectedEntriesDigest = "" }},
		{"digest_mismatch_expected", func(r *desktopstore.RecoverResult) {
			r.ExpectedEntriesDigest = digestOfEntries(map[string]string{"a": "2"})
		}},
		{"entries_content_mismatch_digest", func(r *desktopstore.RecoverResult) { r.Entries = map[string]string{"a": "2"} }},
		{"nil_entries", func(r *desktopstore.RecoverResult) { r.Entries = nil }},
		{"main_sha_empty", func(r *desktopstore.RecoverResult) { r.MainSHA256 = "" }},
		{"frozen_flag", func(r *desktopstore.RecoverResult) { r.Frozen = true }},
		{"needs_recovery_flag", func(r *desktopstore.RecoverResult) { r.NeedsRecovery = true }},
		{"error_present", func(r *desktopstore.RecoverResult) { r.Error = "boom" }},
		{"recovered_false", func(r *desktopstore.RecoverResult) { r.Recovered = false }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := goodRecoverResult(entries)
			tc.mod(&r)
			out := persistOutcomeFromRecover(r)
			if out.Status == "recovered" || out.OK || out.Recovered || out.Confirmed {
				t.Fatalf("%s must not map recovered/confirmed: %+v", tc.name, out)
			}
			if !out.Frozen || !out.NeedsRecovery {
				t.Fatalf("%s must stay frozen/needs recovery: %+v", tc.name, out)
			}
		})
	}
	// Clean reload without pending publish maps no_recovery, never saved/confirmed.
	clean := goodRecoverResult(entries)
	clean.Recovered = false
	clean.ExpectedEntriesDigest = ""
	clean.ExpectedMainSHA256 = ""
	clean.MatchesPending = false
	outClean := persistOutcomeFromRecover(clean)
	if outClean.Status != "no_recovery" || outClean.Confirmed || outClean.Recovered {
		t.Fatalf("clean reload must map no_recovery without confirmed: %+v", outClean)
	}
	_ = digest
}

func TestPersistOutcomeFromRecoveryChoiceDefensive(t *testing.T) {
	entries := map[string]string{"external": "payload"}
	digest := digestOfEntries(entries)
	makeChoice := func() desktopstore.RecoverResult {
		return desktopstore.RecoverResult{
			OK: true, Recovered: true, Accepted: true,
			Entries: entries, EntriesDigest: digest, MainSHA256: "main-sha",
			BackupSHA256: "backup-sha", Notice: "accepted",
		}
	}
	if out := persistOutcomeFromRecoveryChoice(makeChoice()); out.Status != "recovered" || !out.OK || !out.Recovered || !out.Confirmed {
		t.Fatalf("valid accept choice should map recovered: %+v", out)
	}
	restored := makeChoice()
	restored.Accepted = false
	restored.Restored = true
	if out := persistOutcomeFromRecoveryChoice(restored); out.Status != "recovered" {
		t.Fatalf("valid restore choice should map recovered: %+v", out)
	}
	cases := []struct {
		name string
		mod  func(r *desktopstore.RecoverResult)
	}{
		{"both_accepted_and_restored", func(r *desktopstore.RecoverResult) { r.Restored = true }},
		{"neither_accepted_nor_restored", func(r *desktopstore.RecoverResult) { r.Accepted = false }},
		{"main_sha_empty", func(r *desktopstore.RecoverResult) { r.MainSHA256 = "" }},
		{"digest_empty", func(r *desktopstore.RecoverResult) { r.EntriesDigest = "" }},
		{"digest_mismatch_content", func(r *desktopstore.RecoverResult) {
			r.EntriesDigest = digestOfEntries(map[string]string{"external": "other"})
		}},
		{"nil_entries", func(r *desktopstore.RecoverResult) { r.Entries = nil }},
		{"frozen_flag", func(r *desktopstore.RecoverResult) { r.Frozen = true }},
		{"needs_recovery_flag", func(r *desktopstore.RecoverResult) { r.NeedsRecovery = true }},
		{"error_present", func(r *desktopstore.RecoverResult) { r.Error = "boom" }},
		{"ok_false", func(r *desktopstore.RecoverResult) { r.OK = false }},
		{"recovered_false", func(r *desktopstore.RecoverResult) { r.Recovered = false }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := makeChoice()
			tc.mod(&r)
			out := persistOutcomeFromRecoveryChoice(r)
			if out.Status == "recovered" || out.OK || out.Recovered || out.Confirmed || !out.Frozen || !out.NeedsRecovery {
				t.Fatalf("%s must be rejected as frozen/unconfirmed: %+v", tc.name, out)
			}
		})
	}
}
