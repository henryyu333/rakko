package l10n

// Keyboard accelerators in the spelling the platform's keyboards use.

import "strings"

// ShortcutLabel renders an Electron-style accelerator in the spelling the
// running platform's keyboards use: macOS glyphs ("⌃⌥Space"), or Windows
// words joined with plus signs ("Ctrl+Alt+Space"). Unknown spellings are
// returned unchanged so a hint never claims a shortcut the app did not
// register.
func ShortcutLabel(acc string) string {
	return ShortcutLabelFor(ForWindows, acc)
}

// ShortcutLabelFor is ShortcutLabel for the named platform.
func ShortcutLabelFor(windows bool, acc string) string {
	tokens, ok := shortcutTokensFor(windows, acc)
	if !ok {
		return acc
	}
	if windows {
		return strings.Join(tokens, "+")
	}
	return strings.Join(tokens, "")
}

// ShortcutTokens splits an accelerator into the keycaps the page draws:
// modifiers as glyphs ("⌃", "⌥", "⌘", "⇧") on macOS and as the words on a
// Windows keyboard ("Ctrl", "Alt", "Shift") there, and the key as it is
// spelled. ok is false for an empty or malformed accelerator, so the row can
// show 「未设置」 instead of claiming a shortcut.
func ShortcutTokens(acc string) (tokens []string, ok bool) {
	return ShortcutTokensFor(ForWindows, acc)
}

// ShortcutTokensFor is ShortcutTokens for the named platform.
func ShortcutTokensFor(windows bool, acc string) (tokens []string, ok bool) {
	return shortcutTokensFor(windows, acc)
}

func shortcutTokensFor(windows bool, acc string) (tokens []string, ok bool) {
	if strings.TrimSpace(acc) == "" {
		return nil, false
	}
	mod := func(mac, win string) string {
		if windows {
			return win
		}
		return mac
	}
	parts := strings.Split(acc, "+")
	tokens = make([]string, 0, len(parts))
	for i, raw := range parts {
		token := strings.TrimSpace(raw)
		if token == "" {
			return nil, false
		}
		if i == len(parts)-1 {
			switch {
			case strings.EqualFold(token, "space"):
				token = "Space"
			case len([]rune(token)) == 1:
				token = strings.ToUpper(token)
			}
			tokens = append(tokens, token)
			continue
		}
		switch strings.ToLower(token) {
		case "cmd", "command", "cmdorctrl":
			tokens = append(tokens, mod("⌘", "Ctrl"))
		case "ctrl", "control":
			tokens = append(tokens, mod("⌃", "Ctrl"))
		case "alt", "option":
			tokens = append(tokens, mod("⌥", "Alt"))
		case "shift":
			tokens = append(tokens, mod("⇧", "Shift"))
		case "super", "meta", "win":
			tokens = append(tokens, mod("⌘", "Win"))
		default:
			return nil, false
		}
	}
	return tokens, true
}
