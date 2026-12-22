package ui

import (
	"errors"
	"strings"
	"testing"

	"github.com/daixijun/kubeconfig-manager/internal/kube"
)

// TestSyncKubeDraft covers when the direct-entry tab re-parses its text.
// The paths that start a parse need a window to land on, so only the ones
// that do not are driven here; the landing itself is TestApplyKubeParse.
func TestSyncKubeDraft(t *testing.T) {
	a := NewApp(nil)
	st := &editState{name: "ctx-a", kubeEd: newYamlEditor("")}

	// An empty editor is not parsed.
	a.syncKubeDraft(st)
	if st.kubeParsing || st.parseSeq != 0 {
		t.Fatalf("empty text started a parse: %+v", st)
	}

	// The same text as last frame is left alone, parse in flight included.
	st.kubeParsing = true
	st.kubeVer = st.kubeEd.Buffer.Version()
	a.syncKubeDraft(st)
	if !st.kubeParsing || st.parseSeq != 0 {
		t.Fatalf("unchanged text was parsed again: %+v", st)
	}

	// Empty text drops the previous outcome. The 清空 button counts on
	// invalidateKubeDraft for this: Set("") on a buffer that is already
	// empty does not move its version.
	st.kubeParsing = true
	st.kubePreview = &kube.KubeconfigSummary{Source: "ctx-a"}
	st.kubeErr = "stale"
	st.invalidateKubeDraft()
	if st.kubeVer == st.kubeEd.Buffer.Version() {
		t.Fatalf("invalidateKubeDraft left kubeVer at %d", st.kubeVer)
	}
	a.syncKubeDraft(st)
	if st.kubeParsing || st.kubePreview != nil || st.kubeErr != "" {
		t.Fatalf("empty text kept its previous outcome: %+v", st)
	}
	if st.kubeVer != st.kubeEd.Buffer.Version() {
		t.Fatalf("kubeVer = %d, want %d", st.kubeVer, st.kubeEd.Buffer.Version())
	}
}

func TestApplyKubeParse(t *testing.T) {
	newDraft := func() *editState {
		return &editState{name: "ctx-a", kubeEd: newYamlEditor(""), kubeParsing: true}
	}
	summary := &kube.KubeconfigSummary{Source: "ctx-a"}
	err := errors.New("内容中没有 context")

	st := newDraft()
	applyKubeParse(st, st.parseSeq, "ctx-a", summary, nil)
	if st.kubeParsing || st.kubePreview != summary || st.kubeErr != "" {
		t.Fatalf("accepted text = %+v", st)
	}

	st = newDraft()
	applyKubeParse(st, st.parseSeq, "ctx-a", nil, err)
	if st.kubeParsing || st.kubePreview != nil || st.kubeErr != "内容中没有 context" {
		t.Fatalf("rejected text = %+v", st)
	}

	// A parse that a newer one superseded, or that belongs to a context
	// other than the one now being edited, changes nothing.
	for _, tc := range []struct {
		seq  uint64
		name string
	}{{0, "ctx-a"}, {5, "ctx-a"}, {1, "ctx-b"}} {
		st := newDraft()
		st.parseSeq = 1
		applyKubeParse(st, tc.seq, tc.name, summary, nil)
		if !st.kubeParsing || st.kubePreview != nil {
			t.Fatalf("parse (seq %d, %s) was applied over a newer state: %+v", tc.seq, tc.name, st)
		}
	}
}

func TestPickedNote(t *testing.T) {
	for _, tc := range []struct {
		sum  kube.KubeconfigSummary
		want string
	}{
		{kube.KubeconfigSummary{Picked: "name"}, ""},
		{kube.KubeconfigSummary{Picked: "only"}, "（内容仅含这一个 context）"},
		{kube.KubeconfigSummary{Picked: "current", Contexts: 3}, "（内容含 3 个 context，按 current-context 选取）"},
	} {
		if got := pickedNote(&tc.sum); got != tc.want {
			t.Fatalf("pickedNote(%+v) = %q, want %q", tc.sum, got, tc.want)
		}
	}
}

func TestDescribeReplace(t *testing.T) {
	if got := describeReplace(nil); got != "" {
		t.Fatalf("nil result = %q", got)
	}
	plain := describeReplace(&kube.ReplaceResult{Source: "ctx-a", Cluster: "cluster-a", AuthInfo: "user-a"})
	if plain != "已按 kubeconfig 中的 context「ctx-a」更新（cluster cluster-a，user user-a）" {
		t.Fatalf("plain = %q", plain)
	}

	shared := describeReplace(&kube.ReplaceResult{
		Source: "ctx-a", Cluster: "cluster-a-1", AuthInfo: "user-a", RenamedCluster: "cluster-a",
	})
	if !strings.Contains(shared, "cluster「cluster-a」被其他 context 共享，已另存为「cluster-a-1」") {
		t.Fatalf("shared = %q", shared)
	}

	cleaned := describeReplace(&kube.ReplaceResult{
		Source: "ctx-a", Cluster: "cluster-b", AuthInfo: "user-b",
		RemovedClusters: []string{"cluster-a"}, RemovedAuths: []string{"user-a"},
	})
	if !strings.Contains(cleaned, "已清理 2 个不再被引用的条目") {
		t.Fatalf("cleaned = %q", cleaned)
	}
}
