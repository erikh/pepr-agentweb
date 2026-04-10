package main

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/pepr-io/promptrequest-operator/internal/types"
)

type viewMode int

const (
	viewList viewMode = iota
	viewDetail
	viewCreate
)

// AvailableProviders is the set of LLM providers the form lets you toggle.
var AvailableProviders = []string{"claude", "openai"}

// Messages

type listMsg struct {
	items []types.PromptRequest
	err   error
}

type detailMsg struct {
	item types.PromptRequest
	err  error
}

type createdMsg struct {
	item types.PromptRequest
	err  error
}

type tickMsg struct{}

// Model is the bubbletea model for the TUI. Logic that mutates state lives in
// methods on Model so tests can drive transitions without rendering.
type Model struct {
	client    Client
	namespace string
	mode      viewMode

	items  []types.PromptRequest
	cursor int

	detail        types.PromptRequest
	loadingDetail bool

	prompt     textarea.Model
	providers  map[string]bool
	formCursor int // 0 = textarea, 1..len(AP) = provider toggles, len(AP)+1 = submit

	status string
	err    error

	width, height int
}

// New constructs a Model with the given client and namespace.
func New(client Client, namespace string) Model {
	ta := textarea.New()
	ta.Placeholder = "Enter prompt..."
	ta.SetWidth(78)
	ta.SetHeight(8)
	ta.ShowLineNumbers = false

	providers := make(map[string]bool, len(AvailableProviders))
	for _, p := range AvailableProviders {
		providers[p] = true
	}

	return Model{
		client:    client,
		namespace: namespace,
		mode:      viewList,
		prompt:    ta,
		providers: providers,
	}
}

// Init kicks off the initial list fetch.
func (m Model) Init() tea.Cmd {
	return tea.Batch(m.fetchListCmd(), tickEvery())
}

func tickEvery() tea.Cmd {
	return tea.Tick(3*time.Second, func(time.Time) tea.Msg { return tickMsg{} })
}

// fetchListCmd returns a tea.Cmd that fetches the list of PromptRequests.
func (m Model) fetchListCmd() tea.Cmd {
	client, ns := m.client, m.namespace
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		items, err := client.List(ctx, ns)
		return listMsg{items: items, err: err}
	}
}

func (m Model) fetchDetailCmd(name string) tea.Cmd {
	client, ns := m.client, m.namespace
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		item, err := client.Get(ctx, ns, name)
		return detailMsg{item: item, err: err}
	}
}

// SubmitForm builds the Create command from the form's current state.
// Exposed (capitalized) so tests can invoke it directly.
func (m Model) SubmitForm() tea.Cmd {
	client, ns := m.client, m.namespace
	prompt := strings.TrimSpace(m.prompt.Value())
	providers := m.SelectedProviders()
	name := generateName()
	return func() tea.Msg {
		if prompt == "" {
			return createdMsg{err: fmt.Errorf("prompt is empty")}
		}
		if len(providers) == 0 {
			return createdMsg{err: fmt.Errorf("no providers selected")}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		pr, err := client.Create(ctx, ns, name, prompt, providers)
		return createdMsg{item: pr, err: err}
	}
}

// SelectedProviders returns the providers currently checked in the form,
// in the order defined by AvailableProviders.
func (m Model) SelectedProviders() []string {
	out := make([]string, 0, len(AvailableProviders))
	for _, p := range AvailableProviders {
		if m.providers[p] {
			out = append(out, p)
		}
	}
	return out
}

// ToggleProvider flips the selection state of the provider at index i.
func (m *Model) ToggleProvider(i int) {
	if i < 0 || i >= len(AvailableProviders) {
		return
	}
	p := AvailableProviders[i]
	m.providers[p] = !m.providers[p]
}

// SetItems replaces the list of items, clamping the cursor.
func (m *Model) SetItems(items []types.PromptRequest) {
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].Metadata.Name < items[j].Metadata.Name
	})
	m.items = items
	if m.cursor >= len(items) {
		m.cursor = len(items) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
}

// Update is the bubbletea Update method.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.prompt.SetWidth(msg.Width - 4)

	case listMsg:
		if msg.err != nil {
			m.err = msg.err
		} else {
			m.err = nil
			m.SetItems(msg.items)
		}
		return m, nil

	case detailMsg:
		m.loadingDetail = false
		if msg.err != nil {
			m.err = msg.err
		} else {
			m.err = nil
			m.detail = msg.item
		}
		return m, nil

	case createdMsg:
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.err = nil
		m.status = fmt.Sprintf("Submitted %s", msg.item.Metadata.Name)
		m.prompt.Reset()
		m.mode = viewList
		return m, m.fetchListCmd()

	case tickMsg:
		// Auto-refresh while in list view.
		if m.mode == viewList {
			return m, tea.Batch(m.fetchListCmd(), tickEvery())
		}
		return m, tickEvery()

	case tea.KeyMsg:
		return m.handleKey(msg)
	}

	// In create mode let the textarea handle whatever's left.
	if m.mode == viewCreate && m.formCursor == 0 {
		var cmd tea.Cmd
		m.prompt, cmd = m.prompt.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Global bindings.
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	}

	switch m.mode {
	case viewList:
		return m.handleListKey(msg)
	case viewDetail:
		return m.handleDetailKey(msg)
	case viewCreate:
		return m.handleCreateKey(msg)
	}
	return m, nil
}

func (m Model) handleListKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q":
		return m, tea.Quit
	case "j", "down":
		if m.cursor < len(m.items)-1 {
			m.cursor++
		}
	case "k", "up":
		if m.cursor > 0 {
			m.cursor--
		}
	case "n":
		m.mode = viewCreate
		m.formCursor = 0
		m.status = ""
		m.err = nil
		m.prompt.Focus()
		return m, textarea.Blink
	case "r":
		return m, m.fetchListCmd()
	case "enter":
		if len(m.items) == 0 {
			return m, nil
		}
		name := m.items[m.cursor].Metadata.Name
		m.mode = viewDetail
		m.loadingDetail = true
		return m, m.fetchDetailCmd(name)
	}
	return m, nil
}

func (m Model) handleDetailKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "esc":
		m.mode = viewList
	case "r":
		if m.detail.Metadata.Name != "" {
			m.loadingDetail = true
			return m, m.fetchDetailCmd(m.detail.Metadata.Name)
		}
	}
	return m, nil
}

func (m Model) handleCreateKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = viewList
		m.prompt.Blur()
		return m, nil
	case "ctrl+s":
		m.prompt.Blur()
		return m, m.SubmitForm()
	case "tab":
		m.formCursor = (m.formCursor + 1) % (len(AvailableProviders) + 2)
		if m.formCursor == 0 {
			m.prompt.Focus()
			return m, textarea.Blink
		}
		m.prompt.Blur()
		return m, nil
	case "shift+tab":
		m.formCursor = (m.formCursor - 1 + len(AvailableProviders) + 2) % (len(AvailableProviders) + 2)
		if m.formCursor == 0 {
			m.prompt.Focus()
			return m, textarea.Blink
		}
		m.prompt.Blur()
		return m, nil
	case " ":
		if m.formCursor >= 1 && m.formCursor <= len(AvailableProviders) {
			m.ToggleProvider(m.formCursor - 1)
			return m, nil
		}
	case "enter":
		if m.formCursor == len(AvailableProviders)+1 {
			return m, m.SubmitForm()
		}
	}
	if m.formCursor == 0 {
		var cmd tea.Cmd
		m.prompt, cmd = m.prompt.Update(msg)
		return m, cmd
	}
	return m, nil
}

// View

var (
	titleStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("13"))
	helpStyle     = lipgloss.NewStyle().Faint(true)
	selectedStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("11"))
	errorStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	okStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	phaseStyle    = map[string]lipgloss.Style{
		"Pending":   lipgloss.NewStyle().Foreground(lipgloss.Color("8")),
		"Running":   lipgloss.NewStyle().Foreground(lipgloss.Color("12")),
		"Succeeded": lipgloss.NewStyle().Foreground(lipgloss.Color("10")),
		"Failed":    lipgloss.NewStyle().Foreground(lipgloss.Color("9")),
	}
)

func (m Model) View() string {
	switch m.mode {
	case viewList:
		return m.viewListView()
	case viewDetail:
		return m.viewDetailView()
	case viewCreate:
		return m.viewCreateView()
	}
	return ""
}

func (m Model) viewListView() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render(fmt.Sprintf("PromptRequests (ns=%s)", m.namespace)))
	b.WriteString("\n\n")
	if len(m.items) == 0 {
		b.WriteString(helpStyle.Render("No PromptRequests yet. Press 'n' to create one."))
	}
	for i, pr := range m.items {
		phase := "Unknown"
		if pr.Status != nil {
			phase = pr.Status.Phase
		}
		ps := phaseStyle[phase]
		row := fmt.Sprintf("%-30s  %-10s  %s",
			truncate(pr.Metadata.Name, 30),
			ps.Render(phase),
			truncate(pr.Spec.Prompt, 60),
		)
		if i == m.cursor {
			b.WriteString(selectedStyle.Render("> " + row))
		} else {
			b.WriteString("  " + row)
		}
		b.WriteString("\n")
	}
	b.WriteString("\n")
	b.WriteString(m.statusLine())
	b.WriteString("\n")
	b.WriteString(helpStyle.Render("[n] new  [enter] view  [r] refresh  [j/k] move  [q] quit"))
	return b.String()
}

func (m Model) viewDetailView() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("PromptRequest detail"))
	b.WriteString("\n\n")
	if m.loadingDetail {
		b.WriteString("Loading...\n")
	} else {
		pr := m.detail
		phase := "Unknown"
		if pr.Status != nil {
			phase = pr.Status.Phase
		}
		fmt.Fprintf(&b, "Name:      %s\n", pr.Metadata.Name)
		fmt.Fprintf(&b, "Namespace: %s\n", pr.Metadata.Namespace)
		fmt.Fprintf(&b, "Phase:     %s\n", phase)
		fmt.Fprintf(&b, "Providers: %s\n", strings.Join(pr.Spec.Providers, ", "))
		b.WriteString("\nPrompt:\n")
		b.WriteString(pr.Spec.Prompt)
		b.WriteString("\n")
		if pr.Status != nil && len(pr.Status.Results) > 0 {
			b.WriteString("\nResults:\n")
			for _, r := range pr.Status.Results {
				fmt.Fprintf(&b, "\n--- %s ---\n", r.Provider)
				if r.Error != "" {
					b.WriteString(errorStyle.Render(r.Error))
					b.WriteString("\n")
				} else {
					b.WriteString(r.Response)
					b.WriteString("\n")
				}
			}
		}
	}
	b.WriteString("\n")
	b.WriteString(m.statusLine())
	b.WriteString("\n")
	b.WriteString(helpStyle.Render("[r] refresh  [esc/q] back"))
	return b.String()
}

func (m Model) viewCreateView() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("New PromptRequest"))
	b.WriteString("\n\n")
	b.WriteString("Prompt:\n")
	b.WriteString(m.prompt.View())
	b.WriteString("\n\nProviders:\n")
	for i, p := range AvailableProviders {
		mark := "[ ]"
		if m.providers[p] {
			mark = "[x]"
		}
		row := fmt.Sprintf("%s %s", mark, p)
		if m.formCursor == i+1 {
			b.WriteString(selectedStyle.Render("> " + row))
		} else {
			b.WriteString("  " + row)
		}
		b.WriteString("\n")
	}
	submit := "[ Submit ]"
	if m.formCursor == len(AvailableProviders)+1 {
		b.WriteString("\n" + selectedStyle.Render("> "+submit) + "\n")
	} else {
		b.WriteString("\n  " + submit + "\n")
	}
	b.WriteString("\n")
	b.WriteString(m.statusLine())
	b.WriteString("\n")
	b.WriteString(helpStyle.Render("[tab] next  [space] toggle  [ctrl+s] submit  [esc] cancel"))
	return b.String()
}

func (m Model) statusLine() string {
	switch {
	case m.err != nil:
		return errorStyle.Render("Error: " + m.err.Error())
	case m.status != "":
		return okStyle.Render(m.status)
	}
	return ""
}

func truncate(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) <= n {
		return s
	}
	if n <= 1 {
		return s[:n]
	}
	return s[:n-1] + "…"
}

func generateName() string {
	return fmt.Sprintf("tui-%d", time.Now().UnixNano())
}
