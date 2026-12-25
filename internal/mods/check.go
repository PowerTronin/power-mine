package mods

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"power-mine/internal/domain"
)

var searchableID = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,64}$`)

type providers map[string][]string

func (p providers) add(m manifest) {
	p[m.id] = append(p[m.id], m.version)
	for _, alias := range m.provides {
		p[alias] = append(p[alias], m.version)
	}
}

func profileProviders(profile domain.Profile, javaVersion string) providers {
	p := providers{"minecraft": {profile.MinecraftVersion}, "java": {javaVersion}}
	v := profile.Loader.Version
	if v == "" || v == "latest" {
		if _, installed, ok := strings.Cut(profile.Install.Message, " loader "); ok {
			v = strings.TrimSpace(installed)
		}
	}
	switch profile.Loader.Type {
	case domain.LoaderFabric:
		p["fabricloader"] = []string{v}
	case domain.LoaderQuilt:
		p["quilt_loader"] = []string{v}
		p["fabricloader"] = []string{""} // compatibility layer, not the Quilt version
	case domain.LoaderForge:
		p["forge"] = []string{strings.TrimPrefix(v, profile.MinecraftVersion+"-")}
	case domain.LoaderNeoForge:
		p["neoforge"] = []string{v}
	}
	return p
}

func (p providers) check(owner string, rule dependency) (message, missing string) {
	versions := p[rule.id]
	label := rule.id
	if len(rule.ranges) > 0 && rule.ranges[0] != "" && rule.ranges[0] != "*" {
		label += " " + strings.Join(rule.ranges, " or ")
	}
	if len(versions) == 0 {
		if rule.conflict {
			return "", ""
		}
		if searchableID.MatchString(rule.id) && rule.id != "forge" && rule.id != "neoforge" && rule.id != "fabricloader" && rule.id != "quilt_loader" {
			missing = rule.id
		}
		return fmt.Sprintf("%s requires %s, which is missing.", owner, label), missing
	}
	uncertain := false
	for _, version := range versions {
		switch versionMatch(version, rule.ranges) {
		case match:
			if rule.conflict {
				return fmt.Sprintf("%s conflicts with %s.", owner, label), ""
			}
			return "", ""
		case unknown:
			uncertain = true
		}
	}
	if !uncertain && !rule.conflict {
		return fmt.Sprintf("%s requires %s. Found %s.", owner, label, strings.Join(versions, ", ")), ""
	}
	return "", ""
}

// Check inspects enabled client jars without loading code or changing any files.
func (s *Service) Check(profile domain.Profile, javaVersion string) (domain.ModCheck, error) {
	inv, err := scanMods(profile, javaVersion, false)
	return inv.report(), err
}

type installedMod struct {
	name string
	mod  manifest
}

type fileStamp struct {
	size, modified int64
}

type modInventory struct {
	dir                string
	loader             domain.LoaderType
	provided, disabled providers
	owners             map[string]string
	installed          []installedMod
	issues             []domain.ModIssue
	files              map[string]fileStamp
}

func scanMods(profile domain.Profile, javaVersion string, includeDisabled bool) (*modInventory, error) {
	inv := &modInventory{
		dir: filepath.Join(profile.GameDir, "mods"), loader: profile.Loader.Type,
		provided: profileProviders(profile, javaVersion), disabled: providers{},
		owners: map[string]string{}, files: map[string]fileStamp{},
		issues: []domain.ModIssue{},
	}
	if profile.Loader.Type == domain.LoaderVanilla {
		return inv, nil
	}
	entries, err := os.ReadDir(inv.dir)
	if os.IsNotExist(err) {
		return inv, nil
	}
	if err != nil {
		return inv, err
	}
	for _, entry := range entries {
		name := entry.Name()
		disabled := isDisabledModFileName(name)
		if (!isEnabledModFileName(name) && !(includeDisabled && disabled)) || !entry.Type().IsRegular() || strings.HasPrefix(name, ".") {
			continue
		}
		if includeDisabled {
			info, err := entry.Info()
			if err != nil {
				return inv, err
			}
			inv.files[name] = fileStamp{info.Size(), info.ModTime().UnixNano()}
		}
		if err := inv.addJar(inv.dir, name, disabled, false); err != nil && !disabled {
			inv.issues = append(inv.issues, domain.ModIssue{FileName: name, Message: err.Error()})
		}
	}
	return inv, nil
}

// Staged downloads are checked together with the existing mods before publication.
func (inv *modInventory) addJar(dir, name string, disabled, staged bool) error {
	jar, err := zip.OpenReader(filepath.Join(dir, name))
	if err != nil {
		return fmt.Errorf("Cannot read this JAR. Check the file or download it again.")
	}
	defer jar.Close()
	desc, err := readJar(jar.File, inv.loader)
	if err != nil {
		return err
	}
	if staged && len(desc.mods) == 0 {
		return fmt.Errorf("no client mod metadata")
	}
	dest := inv.provided
	if disabled {
		dest = inv.disabled
	}
	if len(desc.nested) > 0 {
		budget := int64(32 << 20)
		for _, m := range bundledMods(jar.File, desc.nested, inv.loader, &budget, 0) {
			dest.add(m)
		}
	}
	for _, m := range desc.mods {
		if staged && len(inv.disabled[m.id]) > 0 {
			return fmt.Errorf("%s is disabled", m.id)
		}
		dest.add(m)
		if disabled {
			continue
		}
		if prev, ok := inv.owners[m.id]; ok {
			inv.issues = append(inv.issues, domain.ModIssue{FileName: name, Message: fmt.Sprintf("Duplicate mod %s. Also provided by %s.", m.id, prev)})
		} else {
			inv.owners[m.id] = name
		}
		inv.installed = append(inv.installed, installedMod{name, m})
	}
	return nil
}

func (inv *modInventory) report() domain.ModCheck {
	report := domain.ModCheck{ModsDir: inv.dir, Issues: append([]domain.ModIssue{}, inv.issues...)}
	for _, item := range inv.installed {
		for _, rule := range item.mod.rules {
			if msg, id := inv.provided.check(item.mod.id, rule); msg != "" {
				report.Issues = append(report.Issues, domain.ModIssue{FileName: item.name, Message: msg, MissingID: id})
			}
		}
	}
	return report
}
