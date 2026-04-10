package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/pepr-io/promptrequest-operator/internal/types"
)

// fakeClient is an in-memory Client for tests.
type fakeClient struct {
	mu         sync.Mutex
	items      []types.PromptRequest
	createErr  error
	listErr    error
	getErr     error
	createCalls []createCall
}

type createCall struct {
	ns        string
	name      string
	prompt    string
	providers []string
}

func (f *fakeClient) List(_ context.Context, ns string) ([]types.PromptRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := make([]types.PromptRequest, 0, len(f.items))
	for _, it := range f.items {
		if it.Metadata.Namespace == ns {
			out = append(out, it)
		}
	}
	return out, nil
}

func (f *fakeClient) Get(_ context.Context, ns, name string) (types.PromptRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getErr != nil {
		return types.PromptRequest{}, f.getErr
	}
	for _, it := range f.items {
		if it.Metadata.Namespace == ns && it.Metadata.Name == name {
			return it, nil
		}
	}
	return types.PromptRequest{}, errors.New("not found")
}

func (f *fakeClient) Create(_ context.Context, ns, name, prompt string, providers []string) (types.PromptRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return types.PromptRequest{}, f.createErr
	}
	f.createCalls = append(f.createCalls, createCall{ns: ns, name: name, prompt: prompt, providers: providers})
	pr := types.PromptRequest{
		Metadata: types.Metadata{Name: name, Namespace: ns},
		Spec:     types.PromptRequestSpec{Prompt: prompt, Providers: providers},
		Status:   &types.PromptRequestStatus{Phase: "Pending"},
	}
	f.items = append(f.items, pr)
	return pr, nil
}

// runCmd executes a tea.Cmd to obtain its message, returning nil if cmd is nil.
func runCmd(cmd tea.Cmd) tea.Msg {
	if cmd == nil {
		return nil
	}
	return cmd()
}

func TestNew_DefaultsAllProvidersSelected(t *testing.T) {
	m := New(&fakeClient{}, "default")
	got := m.SelectedProviders()
	if len(got) != len(AvailableProviders) {
		t.Fatalf("expected all providers selected, got %v", got)
	}
}

func TestToggleProvider(t *testing.T) {
	m := New(&fakeClient{}, "default")
	m.ToggleProvider(0) // turn off claude
	got := m.SelectedProviders()
	if len(got) != len(AvailableProviders)-1 {
		t.Fatalf("expected %d providers, got %v", len(AvailableProviders)-1, got)
	}
	for _, p := range got {
		if p == "claude" {
			t.Fatalf("claude should be unselected, got %v", got)
		}
	}
	m.ToggleProvider(0) // turn back on
	if len(m.SelectedProviders()) != len(AvailableProviders) {
		t.Fatalf("expected all providers selected again")
	}
	// out-of-range no-op
	m.ToggleProvider(99)
}

func TestSubmitForm_CreatesPromptRequest(t *testing.T) {
	fc := &fakeClient{}
	m := New(fc, "ns1")
	m.prompt.SetValue("hello world")

	msg := runCmd(m.SubmitForm())
	cm, ok := msg.(createdMsg)
	if !ok {
		t.Fatalf("expected createdMsg, got %T", msg)
	}
	if cm.err != nil {
		t.Fatalf("unexpected error: %v", cm.err)
	}
	if len(fc.createCalls) != 1 {
		t.Fatalf("expected 1 create call, got %d", len(fc.createCalls))
	}
	call := fc.createCalls[0]
	if call.ns != "ns1" {
		t.Errorf("ns mismatch: %q", call.ns)
	}
	if call.prompt != "hello world" {
		t.Errorf("prompt mismatch: %q", call.prompt)
	}
	if len(call.providers) != len(AvailableProviders) {
		t.Errorf("providers mismatch: %v", call.providers)
	}
	if !strings.HasPrefix(call.name, "tui-") {
		t.Errorf("expected generated name with tui- prefix, got %q", call.name)
	}
}

func TestSubmitForm_EmptyPromptFails(t *testing.T) {
	fc := &fakeClient{}
	m := New(fc, "ns1")
	m.prompt.SetValue("   ") // whitespace only
	msg := runCmd(m.SubmitForm())
	cm, ok := msg.(createdMsg)
	if !ok {
		t.Fatalf("expected createdMsg, got %T", msg)
	}
	if cm.err == nil {
		t.Fatalf("expected error for empty prompt")
	}
	if len(fc.createCalls) != 0 {
		t.Fatalf("create should not be called on empty prompt")
	}
}

func TestSubmitForm_NoProvidersFails(t *testing.T) {
	fc := &fakeClient{}
	m := New(fc, "ns1")
	m.prompt.SetValue("hi")
	for i := range AvailableProviders {
		m.ToggleProvider(i)
	}
	msg := runCmd(m.SubmitForm())
	cm, ok := msg.(createdMsg)
	if !ok {
		t.Fatalf("expected createdMsg, got %T", msg)
	}
	if cm.err == nil {
		t.Fatalf("expected error when no providers selected")
	}
}

func TestUpdate_ListMsg_PopulatesItemsSorted(t *testing.T) {
	m := New(&fakeClient{}, "default")
	items := []types.PromptRequest{
		{Metadata: types.Metadata{Name: "zeta"}},
		{Metadata: types.Metadata{Name: "alpha"}},
		{Metadata: types.Metadata{Name: "mu"}},
	}
	out, _ := m.Update(listMsg{items: items})
	m2 := out.(Model)
	if len(m2.items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(m2.items))
	}
	want := []string{"alpha", "mu", "zeta"}
	for i, name := range want {
		if m2.items[i].Metadata.Name != name {
			t.Errorf("items[%d] = %q, want %q", i, m2.items[i].Metadata.Name, name)
		}
	}
}

func TestUpdate_ListMsg_RecordsError(t *testing.T) {
	m := New(&fakeClient{}, "default")
	out, _ := m.Update(listMsg{err: errors.New("boom")})
	m2 := out.(Model)
	if m2.err == nil || m2.err.Error() != "boom" {
		t.Fatalf("expected boom error, got %v", m2.err)
	}
}

func TestUpdate_CreatedMsg_ResetsFormAndRefreshes(t *testing.T) {
	fc := &fakeClient{}
	m := New(fc, "default")
	m.mode = viewCreate
	m.prompt.SetValue("question?")
	pr := types.PromptRequest{Metadata: types.Metadata{Name: "tui-1", Namespace: "default"}}

	out, cmd := m.Update(createdMsg{item: pr})
	m2 := out.(Model)
	if m2.mode != viewList {
		t.Errorf("expected mode=viewList after submit, got %v", m2.mode)
	}
	if m2.prompt.Value() != "" {
		t.Errorf("expected prompt cleared, got %q", m2.prompt.Value())
	}
	if !strings.Contains(m2.status, "tui-1") {
		t.Errorf("expected status to mention name, got %q", m2.status)
	}
	if cmd == nil {
		t.Fatalf("expected refresh cmd after create")
	}
}

func TestHandleListKey_NavigatesAndOpensDetail(t *testing.T) {
	fc := &fakeClient{
		items: []types.PromptRequest{
			{Metadata: types.Metadata{Name: "a", Namespace: "default"}, Status: &types.PromptRequestStatus{Phase: "Succeeded"}},
			{Metadata: types.Metadata{Name: "b", Namespace: "default"}, Status: &types.PromptRequestStatus{Phase: "Pending"}},
		},
	}
	m := New(fc, "default")
	// Seed via list message
	out, _ := m.Update(listMsg{items: fc.items})
	m = out.(Model)

	// Move down and enter
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = out.(Model)
	if m.cursor != 1 {
		t.Fatalf("cursor expected 1 after j, got %d", m.cursor)
	}
	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(Model)
	if m.mode != viewDetail {
		t.Fatalf("expected viewDetail, got %v", m.mode)
	}
	if !m.loadingDetail {
		t.Fatalf("expected loadingDetail true")
	}
	// Cmd should fetch the second item
	msg := runCmd(cmd)
	dm, ok := msg.(detailMsg)
	if !ok {
		t.Fatalf("expected detailMsg, got %T", msg)
	}
	if dm.item.Metadata.Name != "b" {
		t.Errorf("expected detail for 'b', got %q", dm.item.Metadata.Name)
	}
}

func TestHandleListKey_NPressOpensCreate(t *testing.T) {
	m := New(&fakeClient{}, "default")
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	m = out.(Model)
	if m.mode != viewCreate {
		t.Fatalf("expected viewCreate, got %v", m.mode)
	}
	if m.formCursor != 0 {
		t.Fatalf("expected formCursor=0, got %d", m.formCursor)
	}
}

func TestHandleCreateKey_TabCyclesAndSpaceToggles(t *testing.T) {
	m := New(&fakeClient{}, "default")
	m.mode = viewCreate
	// Tab from textarea (0) -> first provider (1)
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = out.(Model)
	if m.formCursor != 1 {
		t.Fatalf("expected formCursor=1, got %d", m.formCursor)
	}
	// Space toggles provider 0 (claude) off
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
	m = out.(Model)
	if m.providers["claude"] {
		t.Fatalf("claude should be off after space")
	}
	// Tab to next provider, then to submit
	for i := 0; i < len(AvailableProviders); i++ {
		out, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
		m = out.(Model)
	}
	if m.formCursor != len(AvailableProviders)+1 {
		t.Fatalf("expected formCursor on submit (%d), got %d", len(AvailableProviders)+1, m.formCursor)
	}
}

func TestHandleCreateKey_EscReturnsToList(t *testing.T) {
	m := New(&fakeClient{}, "default")
	m.mode = viewCreate
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = out.(Model)
	if m.mode != viewList {
		t.Fatalf("expected viewList after esc, got %v", m.mode)
	}
}

func TestHandleDetailKey_EscReturnsToList(t *testing.T) {
	m := New(&fakeClient{}, "default")
	m.mode = viewDetail
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = out.(Model)
	if m.mode != viewList {
		t.Fatalf("expected viewList after esc, got %v", m.mode)
	}
}

func TestSetItems_ClampsCursor(t *testing.T) {
	m := New(&fakeClient{}, "default")
	m.cursor = 10
	m.SetItems([]types.PromptRequest{
		{Metadata: types.Metadata{Name: "a"}},
		{Metadata: types.Metadata{Name: "b"}},
	})
	if m.cursor != 1 {
		t.Errorf("expected cursor clamped to 1, got %d", m.cursor)
	}
	m.SetItems(nil)
	if m.cursor != 0 {
		t.Errorf("expected cursor 0 for empty list, got %d", m.cursor)
	}
}

func TestTruncate(t *testing.T) {
	cases := []struct {
		in  string
		n   int
		out string
	}{
		{"hello", 10, "hello"},
		{"hello world", 5, "hell…"},
		{"a\nb", 5, "a b"},
	}
	for _, c := range cases {
		got := truncate(c.in, c.n)
		if got != c.out {
			t.Errorf("truncate(%q, %d) = %q, want %q", c.in, c.n, got, c.out)
		}
	}
}

func TestView_RendersListAndCreate(t *testing.T) {
	m := New(&fakeClient{}, "default")
	out, _ := m.Update(listMsg{items: []types.PromptRequest{
		{Metadata: types.Metadata{Name: "alpha"}, Spec: types.PromptRequestSpec{Prompt: "hi"}, Status: &types.PromptRequestStatus{Phase: "Pending"}},
	}})
	m = out.(Model)
	if !strings.Contains(m.View(), "alpha") {
		t.Errorf("list view should contain item name")
	}
	m.mode = viewCreate
	if !strings.Contains(m.View(), "Submit") {
		t.Errorf("create view should contain submit button")
	}
}
