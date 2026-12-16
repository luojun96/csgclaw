package dsh

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"csgclaw/internal/agentengine/contract"
	"csgclaw/internal/dshcli"
	agentruntime "csgclaw/internal/runtime"
	"csgclaw/internal/scion"
	"csgclaw/internal/taskconfig"
)

func TestScionTaskEnvAppliesPerTurnAndRestores(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX helper")
	}
	root := t.TempDir()
	launcher := filepath.Join(root, "dsh-test")
	if err := os.WriteFile(launcher, []byte("#!/bin/sh\nexec \"$DSH_TEST_BINARY\" -test.run=TestDSHHelperProcess\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GO_WANT_DSH_HELPER_PROCESS", "1")
	t.Setenv("DSH_TEST_UNIQUE_SESSIONS", "1")
	t.Setenv("DSH_TEST_BINARY", os.Args[0])
	t.Setenv("DSH_TEST_SESSION_RECORD", filepath.Join(root, "record.json"))
	profile := agentruntime.Profile{BaseURL: "https://gateway.example/v1", APIKey: "test-key", ModelID: "test-model", ReasoningEffort: "auto"}
	ref := AgentRef{ID: "agent-test", Name: "test", RuntimeID: "rt-agent-test", Profile: profile}
	home := filepath.Join(root, "agent")
	workspace := filepath.Join(home, hostStateDirName, workspaceDirName)
	if err := os.MkdirAll(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "index.html"), []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	rt := New(Dependencies{
		ResolveBinary: func(context.Context) (dshcli.Info, error) { return dshcli.Info{Path: launcher}, nil },
		ResolveAgent:  func(agentruntime.Handle) (AgentRef, error) { return ref, nil },
		AgentHome:     func(string) (string, error) { return home, nil },
		ResolveRoomProfile: func(string, string, taskconfig.Config) (agentruntime.Profile, error) {
			return profile, nil
		},
	})
	t.Cleanup(func() { _ = rt.Close() })
	conversation := rt.Conversation(ref.RuntimeID)
	run := func(key string, task *scion.TaskContext) *process {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		request := contract.TurnRequest{
			ID:              "turn",
			ConversationKey: contract.ConversationKey(key),
			Input:           []contract.InputPart{{Kind: contract.InputPartText, Text: "hello"}},
			ScionTask:       task,
		}
		result := conversation.Run(ctx, request, contract.EventSinkFunc(func(context.Context, contract.TurnEvent) error { return nil }))
		for _, file := range result.RuntimeFiles {
			file.Cleanup()
		}
		if result.Status != contract.TurnSucceeded {
			t.Fatalf("run %s: %+v", key, result)
		}
		proc, err := rt.process(ref.RuntimeID)
		if err != nil {
			t.Fatal(err)
		}
		return proc
	}
	firstTask := &scion.TaskContext{Env: map[string]string{scion.EnvTaskToken: "scna_wk_first", scion.EnvRepo: "OpenCSG/demo"}}
	first := run("one", firstTask)
	firstEnv := environmentMap(first.environment)
	if firstEnv[scion.EnvTaskToken] != "scna_wk_first" || firstEnv[scion.EnvRepo] != "OpenCSG/demo" {
		t.Fatalf("first environment missing scion env: %#v", firstEnv)
	}
	second := run("two", &scion.TaskContext{Env: map[string]string{scion.EnvTaskToken: "scna_wk_second"}})
	if second == first {
		t.Fatal("changed scion task env did not restart the process")
	}
	secondEnv := environmentMap(second.environment)
	if secondEnv[scion.EnvTaskToken] != "scna_wk_second" || secondEnv[scion.EnvRepo] != "" {
		t.Fatalf("second environment = %#v", secondEnv)
	}
	third := run("three", nil)
	if third == second {
		t.Fatal("cleared scion task env did not restart the process")
	}
	thirdEnv := environmentMap(third.environment)
	if thirdEnv[scion.EnvTaskToken] != "" || thirdEnv[scion.EnvRepo] != "" {
		t.Fatalf("scion env lingered after task turn: %#v", thirdEnv)
	}
}
