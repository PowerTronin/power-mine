package platform

import (
	"path/filepath"
	"testing"
)

func TestAppDataDir(t *testing.T) {
	tests := []struct {
		name         string
		goos         string
		home         string
		dataHome     string
		localAppData string
		want         string
		wantErr      bool
	}{
		{
			name:         "windows local app data",
			goos:         "windows",
			home:         `C:\Users\player`,
			localAppData: `C:\Users\player\AppData\Local`,
			want:         filepath.Join(`C:\Users\player\AppData\Local`, AppName),
		},
		{
			name: "windows home fallback",
			goos: "windows",
			home: `C:\Users\player`,
			want: filepath.Join(`C:\Users\player`, "AppData", "Local", AppName),
		},
		{
			name:     "linux xdg override",
			goos:     "linux",
			home:     "/home/player",
			dataHome: "/data",
			want:     filepath.Join("/data", LinuxAppDir),
		},
		{
			name: "linux default",
			goos: "linux",
			home: "/home/player",
			want: filepath.Join("/home/player", ".local", "share", LinuxAppDir),
		},
		{
			name:    "unsupported platform",
			goos:    "plan9",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := appDataDir(tt.goos, tt.home, tt.dataHome, tt.localAppData)
			if (err != nil) != tt.wantErr {
				t.Fatalf("appDataDir() error = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("appDataDir() = %q, want %q", got, tt.want)
			}
		})
	}
}
