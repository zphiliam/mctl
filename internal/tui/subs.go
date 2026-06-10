package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"mctl/internal/config"
	"mctl/internal/format"
	"mctl/internal/patch"
	"mctl/internal/systemd"
)

type subsState int

const (
	subsStateList    subsState = iota
	subsStateAdd               // add-form visible
	subsStateConfirm           // confirm delete
)

type subEntry struct {
	sub     config.Subscription
	active  bool
	exists  bool
	size    int64
	modtime time.Time
}

// Messages
type (
	subsSavedMsg   struct{ entries []subEntry }
	subsUpdatedMsg struct {
		name          string
		err           error
		activeChanged bool
	}
	subsRestartedMsg struct {
		triggered bool
		needsSudo bool // active service is system-mode and we're not root
		err       error
	}
)

type subsModel struct {
	cfg            *config.Config
	entries        []subEntry
	cursor         int
	state          subsState
	updating       map[string]bool
	pendingRestart bool

	// add form
	nameInput  textinput.Model
	urlInput   textinput.Model
	formFocus  int // 0=name, 1=url
	formErr    string

	// confirm delete
	confirmIdx int

	flash    string
	flashErr bool
	spin     spinner.Model
	w, h     int
}

func newSubsModel(cfg *config.Config) subsModel {
	ni := textinput.New()
	ni.Placeholder = "e.g. main"
	ni.CharLimit = 64
	ni.Width = 32

	ui := textinput.New()
	ui.Placeholder = "https://..."
	ui.CharLimit = 512
	ui.Width = 52

	s := spinner.New()
	s.Spinner = spinner.MiniDot
	s.Style = styleYellow

	return subsModel{
		cfg:       cfg,
		entries:   loadSubEntries(cfg),
		updating:  make(map[string]bool),
		nameInput: ni,
		urlInput:  ui,
		spin:      s,
	}
}

func loadSubEntries(cfg *config.Config) []subEntry {
	activeLink, _ := os.Readlink(filepath.Join(cfg.ConfigDir, config.ActiveConfigName))
	entries := make([]subEntry, len(cfg.Subscriptions))
	for i, sub := range cfg.Subscriptions {
		path := filepath.Join(cfg.ConfigDir, sub.Output)
		active := activeLink == sub.Output || activeLink == path
		e := subEntry{sub: sub, active: active}
		if info, err := os.Stat(path); err == nil {
			e.exists = true
			e.size = info.Size()
			e.modtime = info.ModTime()
		}
		entries[i] = e
	}
	return entries
}

func (m subsModel) Init() tea.Cmd {
	return nil
}

func (m subsModel) Update(msg tea.Msg) (pageModel, tea.Cmd) {
	switch msg := msg.(type) {
	case subsUpdatedMsg:
		delete(m.updating, msg.name)
		m.entries = loadSubEntries(m.cfg)
		if m.cursor >= len(m.entries) && m.cursor > 0 {
			m.cursor = len(m.entries) - 1
		}
		if msg.err != nil {
			m.flash = "Update failed: " + msg.err.Error()
			m.flashErr = true
		} else {
			m.flash = "✓ Updated: " + msg.name
			m.flashErr = false
			if msg.activeChanged {
				m.pendingRestart = true
			}
		}
		cmds := []tea.Cmd{clearFlashCmdTyped(), emitMsg(subsChangedMsg{})}
		if len(m.updating) == 0 && m.pendingRestart {
			m.pendingRestart = false
			cmds = append(cmds, restartActiveCmd())
		}
		return m, tea.Batch(cmds...)

	case subsRestartedMsg:
		if !msg.triggered {
			return m, nil
		}
		switch {
		case msg.needsSudo:
			m.flash = "Updated — restart system service: sudo systemctl restart mihomo"
			m.flashErr = true
		case msg.err != nil:
			m.flash = "Auto-restart failed: " + msg.err.Error()
			m.flashErr = true
		default:
			m.flash = "✓ Restarted mihomo"
			m.flashErr = false
		}
		return m, tea.Batch(clearFlashCmdTyped(), emitMsg(svcChangedMsg{}))

	case subsSavedMsg:
		m.entries = msg.entries
		return m, emitMsg(subsChangedMsg{})

	case clearFlashMsg:
		m.flash = ""
		return m, nil

	case spinner.TickMsg:
		if len(m.updating) > 0 {
			var cmd tea.Cmd
			m.spin, cmd = m.spin.Update(msg)
			return m, cmd
		}
	}

	// Key events
	msg2, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}

	switch m.state {
	case subsStateAdd:
		return m.updateAddForm(msg2)
	case subsStateConfirm:
		return m.updateConfirm(msg2)
	default:
		return m.updateList(msg2)
	}
}

func (m subsModel) updateList(msg tea.KeyMsg) (pageModel, tea.Cmd) {
	switch msg.String() {
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down", "j":
		if m.cursor < len(m.entries)-1 {
			m.cursor++
		}
	case "enter":
		if len(m.entries) > 0 {
			return m, useSubCmd(m.cfg, m.entries[m.cursor].sub.Name)
		}
	case "u":
		if len(m.entries) > 0 {
			return m, m.startUpdate(m.entries[m.cursor].sub.Name)
		}
	case "U":
		return m, m.startUpdateAll()
	case "a":
		m.state = subsStateAdd
		m.formErr = ""
		m.nameInput.SetValue("")
		m.urlInput.SetValue("")
		m.formFocus = 0
		m.nameInput.Focus()
		m.urlInput.Blur()
		return m, textinput.Blink
	case "d":
		if len(m.entries) > 0 {
			m.state = subsStateConfirm
			m.confirmIdx = m.cursor
		}
	}
	return m, nil
}

func (m subsModel) updateAddForm(msg tea.KeyMsg) (pageModel, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.state = subsStateList
		m.nameInput.Blur()
		m.urlInput.Blur()
		return m, nil
	case "tab", "down":
		m.formFocus = (m.formFocus + 1) % 2
		if m.formFocus == 0 {
			m.nameInput.Focus()
			m.urlInput.Blur()
		} else {
			m.urlInput.Focus()
			m.nameInput.Blur()
		}
		return m, textinput.Blink
	case "shift+tab", "up":
		m.formFocus = (m.formFocus - 1 + 2) % 2
		if m.formFocus == 0 {
			m.nameInput.Focus()
			m.urlInput.Blur()
		} else {
			m.urlInput.Focus()
			m.nameInput.Blur()
		}
		return m, textinput.Blink
	case "enter":
		if m.formFocus == 0 {
			// Move to URL field
			m.formFocus = 1
			m.urlInput.Focus()
			m.nameInput.Blur()
			return m, textinput.Blink
		}
		// Submit form
		name := strings.TrimSpace(m.nameInput.Value())
		url := strings.TrimSpace(m.urlInput.Value())
		if name == "" {
			m.formErr = "Name is required"
			return m, nil
		}
		if url == "" {
			m.formErr = "URL is required"
			return m, nil
		}
		if sub, _ := m.cfg.FindSub(name); sub != nil {
			m.formErr = fmt.Sprintf("subscription %q already exists", name)
			return m, nil
		}
		return m, saveSubCmd(m.cfg, name, url)
	}

	// Delegate to focused input
	var cmd tea.Cmd
	if m.formFocus == 0 {
		m.nameInput, cmd = m.nameInput.Update(msg)
	} else {
		m.urlInput, cmd = m.urlInput.Update(msg)
	}
	return m, cmd
}

func (m subsModel) updateConfirm(msg tea.KeyMsg) (pageModel, tea.Cmd) {
	switch msg.String() {
	case "y", "enter":
		if m.confirmIdx >= len(m.entries) {
			m.state = subsStateList
			return m, nil
		}
		name := m.entries[m.confirmIdx].sub.Name
		m.state = subsStateList
		return m, deleteSubCmd(m.cfg, name)
	case "n", "esc", "q":
		// Treat q as cancel here so it can't tear down the TUI mid-confirmation.
		m.state = subsStateList
	}
	return m, nil
}

func (m subsModel) startUpdate(name string) tea.Cmd {
	m.updating[name] = true
	return tea.Batch(m.spin.Tick, updateSubCmd(m.cfg, name))
}

func (m subsModel) startUpdateAll() tea.Cmd {
	if len(m.entries) == 0 {
		return nil
	}
	cmds := make([]tea.Cmd, 0, len(m.entries))
	for _, e := range m.entries {
		m.updating[e.sub.Name] = true
		cmds = append(cmds, updateSubCmd(m.cfg, e.sub.Name))
	}
	cmds = append(cmds, m.spin.Tick)
	return tea.Batch(cmds...)
}

func (m subsModel) View(w, h int) string {
	m.w, m.h = w, h
	switch m.state {
	case subsStateAdd:
		return m.viewAddForm(w)
	case subsStateConfirm:
		return m.viewConfirm(w)
	default:
		return m.viewList(w)
	}
}

func (m subsModel) viewList(w int) string {
	var sb strings.Builder
	sb.WriteString(styleSection.Render("Subscriptions") + "\n")
	sb.WriteString(hline(min(w, 60)) + "\n\n")

	if len(m.entries) == 0 {
		sb.WriteString(styleMuted.Render("  No subscriptions yet.") + "\n")
		sb.WriteString(styleMuted.Render("  Press ") + kh("a", "to add one") + "\n")
		return sb.String()
	}

	for i, e := range m.entries {
		cursor := "  "
		if i == m.cursor {
			cursor = styleYellow.Render("▶ ")
		}

		// Active indicator
		activeDot := "  "
		if e.active {
			activeDot = dot(true) + " "
		}

		// Name column
		name := e.sub.Name
		if e.active {
			name = styleBold.Render(name)
		} else {
			name = styleGray.Render(name)
		}

		// Status column
		var status string
		if m.updating[e.sub.Name] {
			status = styleYellow.Render(m.spin.View() + " updating...")
		} else if !e.exists {
			status = styleRed.Render("not downloaded")
		} else {
			status = styleMuted.Render(format.Bytes(e.size)) +
				"  " + styleDimStyle.Render(timeAgo(e.modtime))
		}

		line := fmt.Sprintf("%s%s%-20s  %s", cursor, activeDot, name, status)
		if i == m.cursor {
			line = styleRowSelected.Width(w).Render(line)
		}
		sb.WriteString(line + "\n")
	}

	if m.flash != "" {
		sb.WriteString("\n")
		if m.flashErr {
			sb.WriteString("  " + styleFlashErr.Render(m.flash))
		} else {
			sb.WriteString("  " + styleFlashOK.Render(m.flash))
		}
		sb.WriteString("\n")
	}

	return sb.String()
}

func (m subsModel) viewAddForm(w int) string {
	var sb strings.Builder
	sb.WriteString(styleSection.Render("Add Subscription") + "\n")
	sb.WriteString(hline(min(w, 60)) + "\n\n")

	label0 := styleInputLabel.Render("Name")
	if m.formFocus == 0 {
		label0 = styleInputLabel.Foreground(cPurple).Render("Name ›")
	}
	sb.WriteString(fmt.Sprintf("  %s\n  %s\n\n", label0, m.nameInput.View()))

	label1 := styleInputLabel.Render("URL")
	if m.formFocus == 1 {
		label1 = styleInputLabel.Foreground(cPurple).Render("URL  ›")
	}
	sb.WriteString(fmt.Sprintf("  %s\n  %s\n\n", label1, m.urlInput.View()))

	if m.formErr != "" {
		sb.WriteString("  " + styleFlashErr.Render("⚠  "+m.formErr) + "\n\n")
	}

	sb.WriteString(styleMuted.Render("  Output filename: ") +
		styleGray.Render(strings.TrimSpace(m.nameInput.Value())+".yaml") + "\n")

	return sb.String()
}

func (m subsModel) viewConfirm(w int) string {
	if m.confirmIdx >= len(m.entries) {
		return ""
	}
	name := m.entries[m.confirmIdx].sub.Name
	var sb strings.Builder
	sb.WriteString(styleSection.Render("Delete Subscription") + "\n")
	sb.WriteString(hline(min(w, 60)) + "\n\n")
	sb.WriteString(fmt.Sprintf("  Delete %q?\n\n", name))
	sb.WriteString(fmt.Sprintf("  %s  %s  %s\n",
		kh("y", "yes, delete"),
		kh("n", "no, keep"),
		kh("esc", "cancel"),
	))
	return sb.String()
}

func (m subsModel) Help() string {
	switch m.state {
	case subsStateAdd:
		return kh("tab", "next field") + "  " + kh("enter", "save") + "  " + kh("esc", "cancel")
	case subsStateConfirm:
		return kh("y", "confirm") + "  " + kh("n/esc", "cancel")
	default:
		return kh("enter", "use") + "  " + kh("u", "update") + "  " + kh("U", "update all") +
			"  " + kh("a", "add") + "  " + kh("d", "delete")
	}
}

// Editing returns true whenever the page should swallow global keys (1-5,
// q, etc.) — both while a form is open and while a confirmation modal is up.
func (m subsModel) Editing() bool { return m.state != subsStateList }

// ── Tea commands ───────────────────────────────────────────────────

func useSubCmd(cfg *config.Config, name string) tea.Cmd {
	return func() tea.Msg {
		sub, _ := cfg.FindSub(name)
		if sub == nil {
			return subsUpdatedMsg{name: name, err: fmt.Errorf("subscription not found")}
		}
		dest := filepath.Join(cfg.ConfigDir, sub.Output)
		if _, err := os.Stat(dest); os.IsNotExist(err) {
			return subsUpdatedMsg{name: name, err: fmt.Errorf("not downloaded yet — press u to download")}
		}
		if err := config.SetActive(cfg.ConfigDir, sub.Output); err != nil {
			return subsUpdatedMsg{name: name, err: err}
		}
		return subsUpdatedMsg{name: name}
	}
}

func saveSubCmd(cfg *config.Config, name, url string) tea.Cmd {
	return func() tea.Msg {
		output := name + ".yaml"
		if err := config.ValidateOutput(output); err != nil {
			return subsUpdatedMsg{name: name, err: err}
		}
		cfg.Subscriptions = append(cfg.Subscriptions, config.Subscription{
			Name:   name,
			URL:    url,
			Output: output,
		})
		if err := cfg.Save(); err != nil {
			return subsUpdatedMsg{name: name, err: err}
		}
		return subsSavedMsg{entries: loadSubEntries(cfg)}
	}
}

func deleteSubCmd(cfg *config.Config, name string) tea.Cmd {
	return func() tea.Msg {
		_, idx := cfg.FindSub(name)
		if idx < 0 {
			return subsUpdatedMsg{name: name, err: fmt.Errorf("not found")}
		}
		cfg.Subscriptions = append(cfg.Subscriptions[:idx], cfg.Subscriptions[idx+1:]...)
		if err := cfg.Save(); err != nil {
			return subsUpdatedMsg{name: name, err: err}
		}
		return subsUpdatedMsg{name: name}
	}
}

func updateSubCmd(cfg *config.Config, name string) tea.Cmd {
	return func() tea.Msg {
		sub, _ := cfg.FindSub(name)
		if sub == nil {
			return subsUpdatedMsg{name: name, err: fmt.Errorf("subscription not found")}
		}

		dest := filepath.Join(cfg.ConfigDir, sub.Output)
		tmp := dest + ".download"

		if err := quietDownload(sub.URL, tmp); err != nil {
			os.Remove(tmp)
			return subsUpdatedMsg{name: name, err: err}
		}

		// Apply patches
		allPatches := config.MergeMaps(cfg.Controller.AsPatches(), cfg.Patches)
		if len(allPatches) > 0 {
			raw, err := os.ReadFile(tmp)
			if err != nil {
				os.Remove(tmp)
				return subsUpdatedMsg{name: name, err: err}
			}
			patched, err := patch.Apply(raw, allPatches)
			if err != nil {
				os.Remove(tmp)
				return subsUpdatedMsg{name: name, err: err}
			}
			if err := os.WriteFile(tmp, patched, 0600); err != nil {
				os.Remove(tmp)
				return subsUpdatedMsg{name: name, err: err}
			}
		}

		if err := os.Rename(tmp, dest); err != nil {
			os.Remove(tmp)
			return subsUpdatedMsg{name: name, err: err}
		}
		_ = os.Chmod(dest, 0600)

		// Auto-create symlink on first download
		activePath := filepath.Join(cfg.ConfigDir, config.ActiveConfigName)
		if _, err := os.Lstat(activePath); os.IsNotExist(err) {
			_ = config.SetActive(cfg.ConfigDir, sub.Output)
		}

		activeChanged := false
		if target, err := os.Readlink(activePath); err == nil {
			activeChanged = target == sub.Output || target == filepath.Join(cfg.ConfigDir, sub.Output)
		}
		return subsUpdatedMsg{name: name, activeChanged: activeChanged}
	}
}

func restartActiveCmd() tea.Cmd {
	return func() tea.Msg {
		// Restarting a system service needs root; surface an actionable hint
		// instead of letting systemctl fail with a permission error.
		if mode := systemd.ActiveMode(); !mode.IsUser() && mode != systemd.ModeUnknown && os.Geteuid() != 0 {
			return subsRestartedMsg{triggered: true, needsSudo: true}
		}
		triggered, err := restartActiveMihomo()
		return subsRestartedMsg{triggered: triggered, err: err}
	}
}

func clearFlashCmdTyped() tea.Cmd {
	return func() tea.Msg {
		time.Sleep(3 * time.Second)
		return clearFlashMsg{}
	}
}

