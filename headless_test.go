package main

import (
	"reflect"
	"testing"
)

func TestQuickPlayArgs(t *testing.T) {
	tests := []struct {
		name         string
		singleplayer string
		multiplayer  string
		want         []string
	}{
		{name: "none"},
		{name: "singleplayer", singleplayer: "Test World", want: []string{"--quickPlaySingleplayer", "Test World"}},
		{name: "multiplayer", multiplayer: "127.0.0.1:25565", want: []string{"--quickPlayMultiplayer", "127.0.0.1:25565"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := quickPlayArgs(test.singleplayer, test.multiplayer); !reflect.DeepEqual(got, test.want) {
				t.Fatalf("quickPlayArgs() = %#v, want %#v", got, test.want)
			}
		})
	}
}

func TestMesaLaunchEnvPreservesPlayerSession(t *testing.T) {
	original := []string{"POWER_MINE_AGENT_PORT=5555", "GALLIUM_DRIVER=other"}
	env := envMap(mesaLaunchEnv(original))
	if env["POWER_MINE_AGENT_PORT"] != "5555" || env["GALLIUM_DRIVER"] != "llvmpipe" || env["LIBGL_ALWAYS_SOFTWARE"] != "true" || env["LP_NUM_THREADS"] == "" {
		t.Fatal(env)
	}
	if original[1] != "GALLIUM_DRIVER=other" {
		t.Fatal("modified original environment")
	}
}
