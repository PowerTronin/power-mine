package minecraft

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"power-mine/internal/domain"
)

// More specific causes take precedence over their wrappers, e.g. a Java
// version error inside a loader's generic ModLoadingException.
type launchProblem uint8

const (
	noProblem launchProblem = iota
	modLoading
	mixinFailure
	incompatibleMods
	duplicateMod
	missingDependency
	oldBytecodeReader
	graphics
	memory
	heap
	reservation
	javaMismatch
)

// LaunchDiagnostics keeps a bounded summary per stream, never raw log text.
type LaunchDiagnostics struct {
	problem      launchProblem
	detail       string
	windowFailed bool
	fatal        bool
}

var (
	javaRequirement = regexp.MustCompile("version ([0-9]{1,2})(?:[.][0-9]+)* or later of ")
	classVersion    = regexp.MustCompile("class file version ([0-9]{2,3})[.]0")
	modID           = regexp.MustCompile("[(]([a-zA-Z0-9_.-]{1,64})[)]")
)

func (d *LaunchDiagnostics) record(problem launchProblem, detail string) {
	if problem > d.problem || (problem == d.problem && d.detail == "") {
		d.problem, d.detail = problem, detail
	}
}

func (d *LaunchDiagnostics) Merge(other LaunchDiagnostics) {
	d.record(other.problem, other.detail)
	d.windowFailed = d.windowFailed || other.windowFailed
	d.fatal = d.fatal || other.fatal
}

func (d *LaunchDiagnostics) Observe(line string) {
	if strings.Contains(line, "[CHAT]") || strings.Contains(line, "[CHAT/") {
		return
	}
	has := func(token string) bool { return strings.Contains(line, token) }
	if has("Failed to create window") {
		d.windowFailed = true
	}
	switch {
	case has("UnsupportedClassVersionError"), has("has been compiled by a more recent version of the Java Runtime"):
		var version string
		if match := classVersion.FindStringSubmatch(line); match != nil {
			// Class file major 52 corresponds to Java 8, 61 to Java 17, etc.
			if major, _ := strconv.Atoi(match[1]); major >= 49 && major < 100 {
				version = strconv.Itoa(major - 44)
			}
		}
		d.record(javaMismatch, version)
	case has("Unsupported class file major version"):
		// This can be an outdated ASM library even on a recent JVM.
		d.record(oldBytecodeReader, "")
	case has("Could not reserve enough space for") && has("object heap"),
		has("There is insufficient memory for the Java Runtime Environment to continue"), has("Native memory allocation (") && has("failed"):
		d.record(reservation, "")
	case has("OutOfMemoryError: Java heap space"), has("OutOfMemoryError: GC overhead limit exceeded"):
		d.record(heap, "")
	case has("java.lang.OutOfMemoryError"), has("OutOfMemoryError:"):
		d.record(memory, "")
	case has("GLFW error 65542:") && has("OpenGL"):
		d.record(graphics, "65542")
	case has("GLFW error 65543:") && has("OpenGL"):
		d.record(graphics, "65543")
	case has("Mod '") && has(" requires ") && (has("missing") || has("wrong version") || has("can't be loaded")):
		_, requirement, _ := strings.Cut(line, " requires ")
		var id string
		if match := modID.FindStringSubmatch(requirement); match != nil {
			id = match[1]
		}
		switch {
		case id == "java" || strings.Contains(requirement, "'Java'"):
			var version string
			if match := javaRequirement.FindStringSubmatch(requirement); match != nil {
				version = match[1]
			}
			d.record(javaMismatch, version)
		case has("which is missing"):
			d.record(missingDependency, id)
		case has("wrong version") || has("can't be loaded"):
			d.record(incompatibleMods, "")
		}
	case has("Missing mandatory dependencies"), has("Missing or unsupported mandatory dependencies"), has("MissingModsException"):
		d.record(missingDependency, "")
	case has("DuplicateModsFound"), has("Found duplicate mods"), has("Duplicate mods found"):
		d.record(duplicateMod, "")
	case has("Incompatible mods found!"), has("Incompatible mod set!"), has("ModResolutionException"),
		has("Mod '") && has(" is incompatible with "), has("Mod resolution encountered an incompatible mod set"), has("Some of your mods are incompatible with the game or each other"):
		d.record(incompatibleMods, "")
	case has("Mixin apply failed"), has("MixinTransformerError"), has("InvalidMixinException"), has("mixin.injection.throwables.InjectionError"):
		d.record(mixinFailure, "")
	case has("ModLoadingException"), has("Loading errors encountered"), has("Failed to load mod "), has("Mod loading has failed"):
		d.record(modLoading, "")
	}
}

func (d LaunchDiagnostics) Message(failed bool) string {
	// Minecraft can catch a window creation failure or write a crash report
	// and exit with code 0. An ordinary warning is insufficient in that case.
	if !failed && !d.fatal && !(d.problem == graphics && d.windowFailed) {
		return ""
	}
	switch d.problem {
	case javaMismatch:
		if d.detail != "" {
			return fmt.Sprintf("The game or a mod requires Java %s or newer. Check the profile's Java runtime or use a mod build compatible with it.", d.detail)
		}
		return "The Java version does not match the game or a mod. Check the profile's Java runtime and the required version in Logs."
	case oldBytecodeReader:
		return "The mod loader or a library cannot read this Java class format. Check the loader version and use mod builds for this Minecraft version."
	case reservation:
		return "Java could not allocate memory. Close other applications or lower Max memory MB in Profile settings. Keep it at least as high as Min memory MB."
	case heap:
		return "Minecraft ran out of Java heap space. If RAM is available, raise Max memory MB in Profile settings or disable memory-intensive mods."
	case memory:
		return "Java ran out of memory. Close other applications and check the OutOfMemoryError in Logs before changing the profile's memory limits."
	case graphics:
		return fmt.Sprintf("Minecraft could not create an OpenGL window (GLFW %s). Update your graphics driver. In a virtual machine, check 3D acceleration and the guest graphics driver.", d.detail)
	case missingDependency:
		if d.detail != "" {
			return fmt.Sprintf("Missing required mod '%s'. Install a version compatible with this Minecraft version and loader. Check Logs for the required version.", d.detail)
		}
		return "A required mod is missing or incompatible. Check Logs for the dependency and install the version required by the loader."
	case duplicateMod:
		return "The loader found duplicate mods. Check Logs for the mod ID and keep only one compatible version enabled."
	case incompatibleMods:
		return "The loader found incompatible mods. Check Logs for conflicting versions and match the mods to the profile's Minecraft version and loader."
	case mixinFailure:
		return "A mod failed to apply a Mixin. Check Logs for the affected mod and try updating or disabling it."
	case modLoading:
		return "A mod failed to load. Check Logs for the affected mod, its dependencies and the required loader version."
	}
	return ""
}

func (d LaunchDiagnostics) Action() *domain.LaunchAction {
	switch d.problem {
	case graphics:
		return &domain.LaunchAction{Kind: "graphics"}
	case memory, heap, reservation:
		return &domain.LaunchAction{Kind: "memory"}
	case javaMismatch:
		major, _ := strconv.Atoi(d.detail)
		return &domain.LaunchAction{Kind: "java", JavaMajor: major}
	case missingDependency:
		if d.detail != "" {
			return &domain.LaunchAction{Kind: "searchMod", ModID: d.detail}
		}
		return &domain.LaunchAction{Kind: "mods"}
	case oldBytecodeReader, duplicateMod, incompatibleMods, mixinFailure, modLoading:
		return &domain.LaunchAction{Kind: "mods"}
	default:
		return nil
	}
}
