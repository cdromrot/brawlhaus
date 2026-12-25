package gui

import (
	"strings"
	"testing"
)

func TestNativePickArgsLinux(t *testing.T) {
	// zenity file with start dir -> trailing slash + title arg
	got := strings.Join(nativePickArgs("zenity", false, "Pick a file", "/home/u"), " ")
	want := "--file-selection --title=Pick a file --filename=/home/u/"
	if got != want {
		t.Fatalf("zenity file args = %q, want %q", got, want)
	}
	// zenity folder
	got = strings.Join(nativePickArgs("zenity", true, "", ""), " ")
	if got != "--file-selection --directory" {
		t.Fatalf("zenity folder args = %q", got)
	}
	// kdialog folder + title
	got = strings.Join(nativePickArgs("kdialog", true, "Choose", "/tmp"), " ")
	if got != "--getexistingdirectory /tmp --title Choose" {
		t.Fatalf("kdialog folder args = %q", got)
	}
	// kdialog file, empty start -> "."
	got = strings.Join(nativePickArgs("kdialog", false, "", ""), " ")
	if got != "--getopenfilename ." {
		t.Fatalf("kdialog file args = %q", got)
	}
	if nativePickArgs("nope", false, "", "") != nil {
		t.Fatal("unknown tool must yield nil args")
	}
}

func TestWindowsPickScript(t *testing.T) {
	ps := buildPickScript(false, "Choose it's file", `C:\games`)
	for _, want := range []string{"System.Windows.Forms.OpenFileDialog", "Choose it''s file", `'C:\games'`, "[Console]::Out.Write($d.FileName)"} {
		if !strings.Contains(ps, want) {
			t.Errorf("file script missing %q: %s", want, ps)
		}
	}
	ps = buildPickScript(true, "Folder", "")
	for _, want := range []string{"FolderBrowserDialog", "[Console]::Out.Write($d.SelectedPath)"} {
		if !strings.Contains(ps, want) {
			t.Errorf("folder script missing %q: %s", want, ps)
		}
	}
}
