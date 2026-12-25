package minecraft

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestLaunchDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name, line, want string
	}{
		{"heap", "Exception in thread \"main\" java.lang.OutOfMemoryError: Java heap space", "raise Max memory MB"},
		{"gc", "java.lang.OutOfMemoryError: GC overhead limit exceeded", "heap space"},
		{"native threads", "java.lang.OutOfMemoryError: unable to create native thread", "check the OutOfMemoryError"},
		{"reservation", "Could not reserve enough space for 4194304KB object heap", "lower Max memory MB"},
		{"java", "java.lang.UnsupportedClassVersionError: LaunchProbe has been compiled by a more recent version of the Java Runtime (class file version 65.0), this version of the Java Runtime only recognizes class file versions up to 61.0", "Java 21 or newer"},
		{"java without version", "UnsupportedClassVersionError: bad version", "Java version"},
		{"asm", "IllegalArgumentException: Unsupported class file major version 65", "loader or a library"},
		{"fabric java", "Mod 'Example' (example) requires version 21 or later of 'Java' (java), but only the wrong version is present: 17!", "Java 21 or newer"},
		{"fabric dependency", "Mod 'Example' (example) 1.0 requires any version of mod 'Fabric API' (fabric-api), which is missing!", "Missing required mod 'fabric-api'"},
		{"forge dependency", "Missing or unsupported mandatory dependencies:", "required mod"},
		{"duplicate", "net.minecraftforge.fml.loading.EarlyLoadingException: Found duplicate mods", "duplicate mods"},
		{"conflict", "Mod 'Example' (example) 1.0 is incompatible with any version of mod 'Other' (other)", "incompatible mods"},
		{"mixin", "Caused by: org.spongepowered.asm.mixin.transformer.throwables.MixinTransformerError", "Mixin"},
		{"loader", "net.neoforged.fml.ModLoadingException: Failed to create mod instance", "mod failed to load"},
		{"chat", "[Render thread/INFO]: [CHAT] java.lang.OutOfMemoryError: Java heap space", ""},
		{"jvm flag", "JVM args: -XX:+HeapDumpOnOutOfMemoryError", ""},
		{"optional mod", "Mod 'Example' (example) recommends any version of mod 'Extra' (extra), which is missing!", ""},
		{"unrelated", "java.lang.ClassNotFoundException: other", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var d LaunchDiagnostics
			d.Observe(tc.line)
			got := d.Message(true)
			if tc.want == "" && got != "" || !strings.Contains(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			if got := d.Message(false); got != "" {
				t.Fatalf("reported failure after clean exit: %q", got)
			}
		})
	}
}

func TestLaunchDiagnosticsCauseAcrossStreams(t *testing.T) {
	var wrapper, cause LaunchDiagnostics
	wrapper.Observe("ModLoadingException")
	wrapper.Observe("Mixin apply failed")
	cause.Observe("Caused by: java.lang.UnsupportedClassVersionError: Example (class file version 61.0)")
	for _, pair := range [][2]LaunchDiagnostics{{wrapper, cause}, {cause, wrapper}} {
		pair[0].Merge(pair[1])
		if got := pair[0].Message(true); !strings.Contains(got, "Java 17") {
			t.Fatalf("expected Java cause, got %q", got)
		}
	}
}

func TestLaunchDiagnosticsReports(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "crash-reports", "old-client.txt"), "UnsupportedClassVersionError")
	logs := TrackLaunchLogs(dir)
	writeTestFile(t, filepath.Join(dir, "crash-reports", "new-server.txt"), "java.lang.OutOfMemoryError")
	if got := logs.Diagnostics().Message(true); got != "" {
		t.Fatalf("diagnosed stale or server report: %q", got)
	}
	writeTestFile(t, filepath.Join(dir, "crash-reports", "new-client.txt"), "java.lang.OutOfMemoryError: Java heap space\n"+strings.Repeat("x", diagnosticLogBytes))
	if got := logs.Diagnostics().Message(false); !strings.Contains(got, "heap space") {
		t.Fatalf("missed crash report: %q", got)
	}
	logs = TrackLaunchLogs(dir)
	writeTestFile(t, filepath.Join(dir, "hs_err_pid1234.log"), "# There is insufficient memory for the Java Runtime Environment to continue.")
	if got := logs.Diagnostics().Message(true); !strings.Contains(got, "lower Max memory") {
		t.Fatalf("missed JVM report: %q", got)
	}
}

func TestLaunchActions(t *testing.T) {
	for _, tc := range []struct {
		line, kind, id string
		major          int
	}{
		{"OutOfMemoryError: Java heap space", "memory", "", 0},
		{"Could not reserve enough space for object heap", "memory", "", 0},
		{"UnsupportedClassVersionError: Example (class file version 65.0)", "java", "", 21},
		{"UnsupportedClassVersionError: bad version", "java", "", 0},
		{"Mod 'Example' (example) requires version 21 or later of 'Java' (java), but only the wrong version is present: 17!", "java", "", 21},
		{"Mod 'Test' (test) requires mod 'API' (fabric-api), which is missing!", "searchMod", "fabric-api", 0},
		{"Mod 'Test' (test) requires mod 'API' (../wrong), which is missing!", "mods", "", 0},
		{"Missing mandatory dependencies", "mods", "", 0},
		{"Found duplicate mods", "mods", "", 0},
		{"Mixin apply failed", "mods", "", 0},
	} {
		t.Run(tc.line, func(t *testing.T) {
			var d LaunchDiagnostics
			d.Observe(tc.line)
			a := d.Action()
			if a == nil || a.Kind != tc.kind || a.ModID != tc.id || a.JavaMajor != tc.major {
				t.Fatalf("unexpected action %+v", a)
			}
		})
	}
}
