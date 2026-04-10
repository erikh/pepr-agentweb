package main

import (
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/pepr-io/promptrequest-operator/internal/k8s"
)

func main() {
	ns := flag.String("namespace", "default", "Kubernetes namespace to watch")
	flag.Parse()

	c, err := k8s.NewClient(false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "kubeconfig error: %v\n", err)
		os.Exit(1)
	}

	m := New(newK8sAdapter(c), *ns)
	p := tea.NewProgram(m, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "tui error: %v\n", err)
		os.Exit(1)
	}
}
