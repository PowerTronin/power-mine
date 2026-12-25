package mods

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"power-mine/internal/domain"
)

type DependencySource interface {
	SearchModrinthMods(context.Context, domain.Profile, string, int) (domain.ModrinthSearchResult, error)
	ModrinthProjectVersions(context.Context, domain.Profile, string) ([]domain.ModrinthVersion, error)
	OpenDownload(context.Context, string) (io.ReadCloser, error)
}

// Keep the exact catalog records on the native side. The UI can only confirm
// a preview, never supply a download URL, destination or replacement version.
type DependencyBatch struct {
	profile  domain.Profile
	files    map[string]fileStamp
	versions []domain.ModrinthVersion
	titles   map[string]string
	roots    map[string]string // mod ID -> project ID
}

const maxBatchFiles = 32

func (s *Service) PlanDependencies(ctx context.Context, source DependencySource, p domain.Profile, java string) (domain.DependencyPlan, *DependencyBatch, error) {
	inv, err := scanMods(p, java, true)
	if err != nil {
		return domain.DependencyPlan{}, nil, err
	}
	plan := domain.DependencyPlan{ModsDir: inv.dir, Files: []domain.DependencyFile{}, Skipped: []string{}}
	batch := &DependencyBatch{profile: p, files: inv.files, titles: map[string]string{}, roots: map[string]string{}}
	missing := map[string][]dependency{}
	for _, item := range inv.installed {
		for _, rule := range item.mod.rules {
			if _, id := inv.provided.check("", rule); id != "" {
				missing[id] = append(missing[id], rule)
			}
		}
	}
	if len(missing) == 0 {
		return plan, nil, nil
	}
	manifest, err := s.readModrinthManifest(p)
	if err != nil {
		return plan, nil, err
	}
	installed := map[string]string{}
	for _, record := range manifest.Installations {
		for _, file := range record.Files {
			if _, ok := inv.files[file.FileName]; ok && isEnabledModFileName(file.FileName) {
				installed[file.ProjectID] = file.VersionID
			}
		}
	}
	projects := map[string]domain.ModrinthProject{}
	for index, id := range slices.Sorted(maps.Keys(missing)) {
		if index >= maxBatchFiles {
			plan.Skipped = append(plan.Skipped, "Review remaining dependencies in another batch.")
			break
		}
		if len(inv.disabled[id]) > 0 {
			plan.Skipped = append(plan.Skipped, id+" is disabled. Enable it manually.")
			continue
		}
		project, err := findDependency(ctx, source, p, id)
		if err == nil {
			// Discard the whole new subtree when one of its requirements fails.
			start := len(batch.versions)
			err = batch.resolve(ctx, source, installed, project.ProjectID, "", missing[id], 0)
			if err != nil {
				batch.versions = batch.versions[:start]
			}
		}
		if ctx.Err() != nil {
			return plan, nil, ctx.Err()
		}
		if err != nil {
			plan.Skipped = append(plan.Skipped, id+" — "+err.Error())
			continue
		}
		batch.roots[id] = project.ProjectID
		projects[project.ProjectID] = project
	}
	for _, v := range batch.versions {
		project := projects[v.ProjectID]
		title := project.Title
		if title == "" {
			title = v.Name
		}
		batch.titles[v.ProjectID] = title
		plan.Files = append(plan.Files, domain.DependencyFile{
			ProjectID: v.ProjectID, Title: title, Author: project.Author,
			Version: v.VersionNumber, FileName: v.File.FileName, Size: v.File.Size,
		})
	}
	return plan, batch, nil
}

func findDependency(ctx context.Context, source DependencySource, p domain.Profile, id string) (domain.ModrinthProject, error) {
	normalize := func(s string) string { return strings.ReplaceAll(strings.ToLower(s), "_", "-") }
	result, err := source.SearchModrinthMods(ctx, p, normalize(id), 20)
	if err != nil {
		return domain.ModrinthProject{}, err
	}
	var exact domain.ModrinthProject
	for _, hit := range result.Hits {
		if normalize(hit.Slug) != normalize(id) || hit.ClientSide == "unsupported" {
			continue
		}
		if exact.ProjectID != "" && exact.ProjectID != hit.ProjectID {
			return exact, fmt.Errorf("multiple matching projects")
		}
		exact = hit
	}
	if exact.ProjectID == "" {
		return exact, fmt.Errorf("no exact Modrinth match")
	}
	return exact, nil
}

func meetsRequirements(v domain.ModrinthVersion, pin string, rules []dependency) bool {
	if pin != "" && v.ID != pin {
		return false
	}
	for _, rule := range rules {
		if versionMatch(v.VersionNumber, rule.ranges) == mismatch {
			return false
		}
	}
	return true
}

func (b *DependencyBatch) resolve(ctx context.Context, source DependencySource, installed map[string]string, project, pin string, rules []dependency, depth int) error {
	if project == "" {
		return fmt.Errorf("required project is unknown")
	}
	if version, ok := installed[project]; ok {
		if depth > 0 && (pin == "" || version == pin) {
			return nil
		}
		return fmt.Errorf("check the installed version of %s", project)
	}
	for _, v := range b.versions {
		if v.ProjectID == project {
			if meetsRequirements(v, pin, rules) {
				return nil
			}
			return fmt.Errorf("conflicting requirements for %s", project)
		}
	}
	if depth > 12 || len(b.versions) >= maxBatchFiles {
		return fmt.Errorf("too many required dependencies")
	}
	versions, err := source.ModrinthProjectVersions(ctx, b.profile, project)
	if err != nil {
		return err
	}
	var chosen domain.ModrinthVersion
	for _, v := range versions {
		if v.ID == "" || v.ProjectID != project || !slices.Contains(v.GameVersions, b.profile.MinecraftVersion) ||
			!slices.Contains(v.Loaders, string(b.profile.Loader.Type)) || !meetsRequirements(v, pin, rules) {
			continue
		}
		if chosen.ID == "" || v.VersionType == "release" {
			chosen = v
		}
		if v.VersionType == "release" {
			break
		}
	}
	if chosen.ID == "" {
		return fmt.Errorf("no compatible version of %s", project)
	}
	file := chosen.File
	name := file.FileName
	u, err := url.Parse(file.URL)
	hash, hashErr := hex.DecodeString(file.SHA1)
	if err != nil || u.Scheme != "https" || u.Host != "cdn.modrinth.com" || u.User != nil ||
		hashErr != nil || len(hash) != sha1.Size || file.Size <= 0 || file.Size > 256<<20 ||
		!isEnabledModFileName(name) || !filepath.IsLocal(name) || name != strings.TrimSpace(name) ||
		strings.HasPrefix(name, ".") || strings.ContainsAny(name, `/\:`) {
		return fmt.Errorf("invalid file details for %s", project)
	}
	for existing, stamp := range b.files {
		if strings.EqualFold(name, trimDisabledSuffix(existing)) {
			// A manually imported library can satisfy the exact requested download.
			if depth > 0 && isEnabledModFileName(existing) && stamp.size == file.Size {
				sum, err := fileSHA1(filepath.Join(b.profile.GameDir, "mods", existing))
				if err == nil && strings.EqualFold(sum, file.SHA1) {
					installed[project] = chosen.ID
					return nil
				}
			}
			return fmt.Errorf("%s is already present", existing)
		}
	}
	for _, v := range b.versions {
		if strings.EqualFold(name, v.File.FileName) {
			return fmt.Errorf("file name conflict for %s", name)
		}
	}
	b.versions = append(b.versions, chosen)
	for _, dep := range chosen.Dependencies {
		if dep.DependencyType == "required" {
			if err := b.resolve(ctx, source, installed, dep.ProjectID, dep.VersionID, nil, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

func stageDependency(ctx context.Context, source DependencySource, dir string, file domain.ModrinthVersionFile) error {
	stream, err := source.OpenDownload(ctx, file.URL)
	if err != nil {
		return err
	}
	defer stream.Close()
	digest := sha1.New()
	data := &io.LimitedReader{R: stream, N: file.Size + 1}
	if err := writeFile(io.TeeReader(data, digest), filepath.Join(dir, file.FileName)); err != nil {
		return err
	}
	if data.N != 1 || !strings.EqualFold(hex.EncodeToString(digest.Sum(nil)), file.SHA1) {
		return fmt.Errorf("download size or checksum mismatch")
	}
	return nil
}

func (s *Service) InstallDependencies(ctx context.Context, source DependencySource, p domain.Profile, java string, b *DependencyBatch) error {
	if b == nil || len(b.versions) == 0 || p.ID != b.profile.ID || p.GameDir != b.profile.GameDir ||
		p.Loader != b.profile.Loader || p.MinecraftVersion != b.profile.MinecraftVersion {
		return fmt.Errorf("profile changed. Review dependencies again")
	}
	dir := filepath.Join(p.GameDir, "mods")
	temp, err := os.MkdirTemp(dir, ".power-mine-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	for _, v := range b.versions {
		if err := stageDependency(ctx, source, temp, v.File); err != nil {
			return fmt.Errorf("%s: %w", v.File.FileName, err)
		}
	}
	inv, err := scanMods(p, java, true)
	if err != nil {
		return err
	}
	if !maps.Equal(inv.files, b.files) {
		return fmt.Errorf("mods changed. Review dependencies again")
	}
	before := inv.report()
	for _, v := range b.versions {
		previous := map[string]int{}
		for id, project := range b.roots {
			if project == v.ProjectID {
				previous[id] = len(inv.provided[id])
			}
		}
		if err := inv.addJar(temp, v.File.FileName, false, true); err != nil {
			return fmt.Errorf("%s: %w", v.File.FileName, err)
		}
		for id, count := range previous {
			if len(inv.provided[id]) == count {
				return fmt.Errorf("%s does not provide %s", v.File.FileName, id)
			}
		}
	}
	for _, issue := range inv.report().Issues {
		if !slices.Contains(before.Issues, issue) {
			return fmt.Errorf("%s: %s", issue.FileName, issue.Message)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.publishDependencies(p, temp, b)
}

// Copy exclusively so a file that appears during validation cannot be replaced.
// Record each project separately, including shared libraries, in one manifest write.
func (s *Service) publishDependencies(p domain.Profile, temp string, batch *DependencyBatch) (err error) {
	manifest, err := s.readModrinthManifest(p)
	if err != nil {
		return err
	}
	var added []string
	defer func() {
		if err != nil {
			for _, path := range added {
				_ = os.Remove(path)
			}
		}
	}()
	for _, v := range batch.versions {
		name := v.File.FileName
		target := filepath.Join(p.GameDir, "mods", name)
		if _, err := os.Lstat(target + ".disabled"); !os.IsNotExist(err) {
			return fmt.Errorf("cannot install %s over a disabled mod", name)
		}
		file, err := os.Open(filepath.Join(temp, name))
		if err != nil {
			return err
		}
		err = writeFile(file, target)
		file.Close()
		if err != nil {
			return err
		}
		added = append(added, target)
		title := batch.titles[v.ProjectID]
		record := modrinthInstallRecord{
			ProjectID: v.ProjectID, ProjectTitle: title, VersionID: v.ID,
			VersionName: v.Name, VersionNumber: v.VersionNumber,
			FileName: name, InstalledAt: time.Now().UTC().Format(time.RFC3339),
			Files: []domain.ModrinthInstalledFile{{
				ProjectID: v.ProjectID, VersionID: v.ID, VersionName: v.Name,
				VersionNumber: v.VersionNumber, FileName: name, DisplayName: title,
			}},
		}
		manifest.upsert(record)
	}
	return s.writeModrinthManifest(p, manifest)
}
