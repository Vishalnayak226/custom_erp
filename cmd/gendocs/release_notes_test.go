package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestDelinkRepoFileReferencesDropsRelativeMDLinkOnly(t *testing.T) {
	got := delinkRepoFileReferences("Full detail in [micro_checklist.md](micro_checklist.md) Stage 35.4.")
	want := "Full detail in micro_checklist.md Stage 35.4."
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestDelinkRepoFileReferencesLeavesExternalLinkAlone(t *testing.T) {
	text := "See the [dashboard](https://grafana.example/d/api-latency) for detail."
	if got := delinkRepoFileReferences(text); got != text {
		t.Fatalf("external link was altered: got %q", got)
	}
}

func TestDelinkRepoFileReferencesLeavesNonMDRelativeLinkAlone(t *testing.T) {
	text := "See the [report](report.csv) for detail."
	if got := delinkRepoFileReferences(text); got != text {
		t.Fatalf("non-.md relative link was altered: got %q", got)
	}
}

func TestParseLedgerEntriesDelinksExcerpt(t *testing.T) {
	source := "## 1. Example Stage (2026-09-06, code + docs)\n\n" +
		"Full item-by-item detail in [micro_checklist.md](micro_checklist.md) Stage 1.\n"
	entries := parseLedgerEntries(source)
	if len(entries) != 1 {
		t.Fatalf("got %d entries", len(entries))
	}
	if want := "Full item-by-item detail in micro_checklist.md Stage 1."; entries[0].Excerpt != want {
		t.Fatalf("got %q, want %q", entries[0].Excerpt, want)
	}
}

// The KB keeps only the newest release notes, on one page (366.2): the newest
// entries are there in order, each once, the oldest are left to the ledger,
// and the page stays within its budget.
func TestReleaseNotesKeepOnlyTheNewestOnOnePage(t *testing.T) {
	var ledger strings.Builder
	const total = 400
	for n := total; n >= 1; n-- {
		ledger.WriteString(fmt.Sprintf("## %d. Stage %d - entry title %d (2026-%02d-%02d, code)\n\n%s\n\n",
			n, n, n, 1+n%12, 1+n%28, strings.Repeat("Opening paragraph words. ", 12)))
	}
	pages := kbReleaseNotes("2026-10-18", ledger.String())
	if len(pages) != 1 {
		t.Fatalf("a %d-entry ledger made %d pages, want 1", total, len(pages))
	}
	page, ok := pages["release-notes.md"]
	if !ok {
		t.Fatal("the page must keep its name, release-notes.md")
	}
	if len(page) > 2*kbReleaseNotesPartBytes {
		t.Errorf("the page is %d bytes", len(page))
	}
	kept := 0
	for n := total; n >= 1; n-- {
		c := strings.Count(page, fmt.Sprintf("**Stage %d - entry title %d**", n, n))
		if c > 1 {
			t.Errorf("entry %d appears %d times", n, c)
		}
		if c == 0 {
			break
		}
		kept++
	}
	if kept == 0 || kept == total {
		t.Fatalf("kept %d of %d entries; want the newest, not all", kept, total)
	}
	for n := total - kept; n >= 1; n-- {
		if strings.Contains(page, fmt.Sprintf("**Stage %d - entry title %d**", n, n)) {
			t.Errorf("older entry %d is on the page after a gap", n)
		}
	}
	if want := fmt.Sprintf("the newest **%d** of **%d** entries", kept, total); !strings.Contains(page, want) {
		t.Errorf("the intro should say %q", want)
	}
}
