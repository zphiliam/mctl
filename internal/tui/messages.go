package tui

import tea "github.com/charmbracelet/bubbletea"

// Cross-page broadcast messages. The root model fans non-key messages out to
// every page; pages opt into these to refresh themselves when state owned
// by another page changes.
type (
	// binaryUpdatedMsg is emitted after the install page finishes installing
	// (or reinstalling) the mihomo binary.
	binaryUpdatedMsg struct{ version string }

	// svcChangedMsg is emitted after any operation that may have changed the
	// service state (e.g. install, restart-after-sub-update, install service).
	svcChangedMsg struct{}

	// subsChangedMsg is emitted after subscriptions are added, removed, or
	// updated so the status page can reload its active-subscription view.
	subsChangedMsg struct{}
)

// emitMsg returns a tea.Cmd that immediately produces the given message,
// useful for fanning out broadcasts after handling another message.
func emitMsg(m tea.Msg) tea.Cmd {
	return func() tea.Msg { return m }
}
