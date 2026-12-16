package helper

import "testing"

func TestCodeFromPath(t *testing.T) {
	for path, want := range map[string]string{
		"/Users/a/Downloads/PatchIn K7QX4M.app/Contents/MacOS/patchin":                                "K7QX4M",
		"/private/var/folders/x/T/AppTranslocation/1-2/d/PatchIn K7QX4M 2.app/Contents/MacOS/patchin": "K7QX4M",
		"/home/a/PatchIn-K7QX4M":                           "K7QX4M",
		"/home/a/PatchIn-K7QX4M (1).exe":                   "K7QX4M",
		"/Applications/PatchIn.app/Contents/MacOS/patchin": "",
		`C:\Users\a\Downloads\PatchIn-K7QX4M (1).exe`:      "K7QX4M",
		`C:\Users\a\Downloads\renamed.exe`:                 "",
		"/home/a/PatchIn-windows.exe":                      "",
	} {
		if got := CodeFromPath(path); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
}
