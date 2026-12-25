package gui

// pick.go: native OS file/folder pickers. Fyne's built-in dialog is only the
// last-resort fallback; on Linux we shell out to the desktop's own picker
// (kdialog on KDE, zenity elsewhere), on Windows to the real Explorer dialogs
// via WinForms, on macOS to osascript.

import "strings"

// pickNativePath opens the OS-native chooser. handled=false means no native
// picker exists at all (caller should fall back to Fyne's dialog);
// handled=true with an empty path means the user cancelled the native dialog
// — that must NOT trigger a fallback dialog.
func pickNativePath(folder bool, title, start string) (path string, handled bool) {
	p, ok := pickNative(folder, title, start)
	return strings.TrimSpace(p), ok
}

// nativePickArgs builds the argv for the Linux dialog tools. Kept separate so
// it is unit-testable.
func nativePickArgs(tool string, folder bool, title, start string) []string {
	switch tool {
	case "kdialog":
		mode := "--getopenfilename"
		if folder {
			mode = "--getexistingdirectory"
		}
		a := []string{mode, start}
		if a[1] == "" {
			a[1] = "."
		}
		if title != "" {
			a = append(a, "--title", title)
		}
		return a
	case "zenity":
		a := []string{"--file-selection"}
		if folder {
			a = append(a, "--directory")
		}
		if title != "" {
			a = append(a, "--title="+title)
		}
		// zenity treats a trailing slash as "start browsing at this dir".
		if start != "" {
			if !strings.HasSuffix(start, "/") {
				start += "/"
			}
			a = append(a, "--filename="+start)
		}
		return a
	}
	return nil
}

func psQuote(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

// buildPickScript assembles the PowerShell snippet; kept pure for tests.
func buildPickScript(folder bool, title, start string) string {
	var b strings.Builder
	b.WriteString("$ErrorActionPreference='Stop'; Add-Type -AssemblyName System.Windows.Forms; ")
	if folder {
		b.WriteString("$d=New-Object System.Windows.Forms.FolderBrowserDialog; ")
		b.WriteString("$d.Description='" + psQuote(title) + "'; ")
		if start != "" {
			b.WriteString("if (Test-Path '" + psQuote(start) + "') { $d.SelectedPath='" + psQuote(start) + "' }; ")
		}
		b.WriteString("if ($d.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) { [Console]::Out.Write($d.SelectedPath) }")
	} else {
		b.WriteString("$d=New-Object System.Windows.Forms.OpenFileDialog; ")
		b.WriteString("$d.Title='" + psQuote(title) + "'; ")
		if start != "" {
			b.WriteString("if (Test-Path '" + psQuote(start) + "') { $d.InitialDirectory='" + psQuote(start) + "' }; ")
		}
		b.WriteString("if ($d.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) { [Console]::Out.Write($d.FileName) }")
	}
	return b.String()
}
