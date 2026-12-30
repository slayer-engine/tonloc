package main

import (
	"bytes"
	"os"
	"os/exec"
	"testing"
)

// TestCLI
//
//	tests: tool, dispatch, measure, serve
//	behaviour: each verb accepts the advertised paths and refuses a missing argument
//	added: 2026-12-29
func TestCLI(t *testing.T) {
	for verb, n := range map[string]int{"serve": 1, "pace": 1, "index": 3, "film": 3, "prompt": 3, "cards": 4, "review": 4, "voice": 4} {
		var log bytes.Buffer
		args := []string{verb, "--dry-run"}
		for range n {
			args = append(args, "missing")
		}
		if tool().Run(args, &log, &log) != 0 || !bytes.Contains(log.Bytes(), []byte("would process")) {
			t.Fatal(verb, log.String())
		}
		if tool().Run(args[:len(args)-1], &log, &log) == 0 {
			t.Fatal(verb)
		}
		if tool().Run(append([]string{verb}, args[2:]...), &log, &log) == 0 {
			t.Fatal("missing input", verb)
		}
	}
}

// TestProgram
//
//	tests: main
//	behaviour: the installed entry point reports the public verbs in agent help
//	added: 2026-12-29
func TestProgram(t *testing.T) {
	if os.Getenv("TONLOC_TEST_ENTRY") == "help" {
		os.Args = []string{"tonloc", "--agent-help"}
		main()
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestProgram$")
	cmd.Env = append(os.Environ(), "TONLOC_TEST_ENTRY=help")
	out, err := cmd.CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte("verb film")) {
		t.Fatal(string(out), err)
	}
}
