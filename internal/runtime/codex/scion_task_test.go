package codex

import (
	"reflect"
	"strings"
	"testing"

	"csgclaw/internal/agentengine/contract"
	agentruntime "csgclaw/internal/runtime"
	"csgclaw/internal/scion"
	"csgclaw/internal/taskconfig"
)

func TestScionTaskEnvReachesReadOnlyAndStandardSession(t *testing.T) {
	profile := agentruntime.Profile{Env: map[string]string{
		scion.EnvTaskToken: "scna_wk_secret",
		scion.EnvRepo:      "OpenCSG/demo",
		"OTHER":            "value",
	}}
	for _, mode := range []string{ExecutionModeReadOnly, ExecutionModeStandard} {
		spec := SessionSpec{Profile: profile, ExecutionMode: mode, CodexHomeDir: t.TempDir()}
		env := scionTestEnvMap(buildSessionEnv(spec))
		if env[scion.EnvTaskToken] != "scna_wk_secret" || env[scion.EnvRepo] != "OpenCSG/demo" {
			t.Fatalf("mode %s: env = %#v", mode, env)
		}
		if mode == ExecutionModeReadOnly && env["OTHER"] != "" {
			t.Fatalf("read-only mode leaked other profile env: %#v", env)
		}
	}
}

func TestScionShellEnvironmentOverrides(t *testing.T) {
	profile := agentruntime.Profile{Env: map[string]string{
		scion.EnvTaskToken: "token",
		scion.EnvRepo:      "OpenCSG/demo",
		"OTHER":            "value",
	}}
	got := scionShellEnvironmentOverrides(profile)
	want := []string{
		"--config", "shell_environment_policy.set.SCION_REPO=" + tomlQuotedKey("OpenCSG/demo"),
		"--config", "shell_environment_policy.set.SCION_TASK_TOKEN=" + tomlQuotedKey("token"),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("overrides = %v, want %v", got, want)
	}
	if got := scionShellEnvironmentOverrides(agentruntime.Profile{}); got != nil {
		t.Fatalf("empty profile overrides = %v", got)
	}
}

func TestConversationRunSettingsMergesScionEnvExclusively(t *testing.T) {
	profile := agentruntime.Profile{ModelID: "model-a", BaseURL: "https://gateway.example/v1", APIKey: "test-key"}
	ref := AgentRef{ID: "agent-one", Name: "one", RuntimeID: "agent-one", Profile: profile}
	rt := New(Dependencies{
		ResolveAgent: func(agentruntime.Handle) (AgentRef, error) { return ref, nil },
		ResolveRoomProfile: func(string, string, taskconfig.Config) (agentruntime.Profile, error) {
			return profile, nil
		},
	})
	h := agentruntime.Handle{RuntimeID: "agent-one"}
	task := &scion.TaskContext{Env: map[string]string{scion.EnvTaskToken: "scna_wk_secret", "SCION_TOKEN": "parent"}}
	desired, scoped, shared, err := rt.conversationRunSettings(h, nil, nil, task)
	if err != nil || scoped != nil || shared {
		t.Fatalf("direct scion settings = %#v, scoped=%v shared=%v err=%v", desired, scoped, shared, err)
	}
	if desired.Profile.Env[scion.EnvTaskToken] != "scna_wk_secret" {
		t.Fatalf("missing scion env: %#v", desired.Profile.Env)
	}
	if _, ok := desired.Profile.Env["SCION_TOKEN"]; ok {
		t.Fatal("merged disallowed env key")
	}
	room := &contract.RoomConfiguration{RoomID: "room-one", Configuration: taskconfig.Config{ModelID: "model-a"}}
	desired, scoped, shared, err = rt.conversationRunSettings(h, room, nil, task)
	if err != nil || scoped != nil || shared || desired.Profile.Env[scion.EnvTaskToken] != "scna_wk_secret" {
		t.Fatalf("room scion settings = %#v, scoped=%v shared=%v err=%v", desired, scoped, shared, err)
	}
	desired, _, _, err = rt.conversationRunSettings(h, nil, nil, nil)
	if err != nil || desired.Profile.Env != nil {
		t.Fatalf("settings without task retained scion env: %#v, err=%v", desired.Profile.Env, err)
	}
	// Ensure the runtime did not mutate the shared agent profile.
	if _, ok := profile.Env[scion.EnvTaskToken]; ok {
		t.Fatal("mutated base profile env")
	}
}

func scionTestEnvMap(environment []string) map[string]string {
	values := make(map[string]string, len(environment))
	for _, item := range environment {
		key, value, ok := strings.Cut(item, "=")
		if ok {
			values[key] = value
		}
	}
	return values
}
