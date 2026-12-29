package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRotateLog(t *testing.T) {
	const old = "previous\n"
	for _, tt := range []struct {
		name        string
		content     string
		otherOutput bool
		saveFails   bool
		wantLog     string // After the process has written "new\n"
		wantSaved   string
	}{
		{name: "at the limit", content: "one\ntwo\n12", wantLog: "one\ntwo\n12new\n", wantSaved: old},
		{name: "cut inside a line", content: "one\ntwo\nthree\nfour\n", wantLog: "new\n", wantSaved: "four\n"},
		{name: "cut at the start of a line", content: "one\ntwo\n1234\nfour\n", wantLog: "new\n", wantSaved: "1234\nfour\n"},
		{name: "stderr is not the log", content: "one\ntwo\nthree\n", otherOutput: true, wantLog: "one\ntwo\nthree\n", wantSaved: old},
		{name: "saving fails", content: "one\ntwo\nthree\n", saveFails: true, wantLog: "one\ntwo\nthree\nnew\n", wantSaved: old},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "monitor.log")
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			check(os.WriteFile(path, []byte(tt.content), 0o644))
			check(os.WriteFile(path+".1", []byte(old), 0o644))
			if tt.saveFails {
				// A directory with the name of the temporary file blocks writing it.
				check(os.MkdirAll(filepath.Join(path+".1.tmp", "blocker"), 0o755))
			}
			outputPath := path
			if tt.otherOutput {
				outputPath = filepath.Join(dir, "other.log")
			}
			output, err := os.OpenFile(outputPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
			check(err)
			defer output.Close()

			if err := rotateLog(path, output, 10); (err != nil) != tt.saveFails {
				t.Errorf("got error %v, want an error: %v", err, tt.saveFails)
			}
			_, err = output.WriteString("new\n")
			check(err)

			for file, want := range map[string]string{path: tt.wantLog, path + ".1": tt.wantSaved} {
				got, err := os.ReadFile(file)
				check(err)
				if string(got) != want {
					t.Errorf("%s: got %q, want %q", filepath.Base(file), got, want)
				}
			}
		})
	}
}
