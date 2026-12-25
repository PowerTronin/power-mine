package profiles

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"power-mine/internal/domain"
	"power-mine/internal/platform"
	"power-mine/internal/storage"
)

var (
	ErrProfileNotFound = errors.New("profile not found")
	ErrInvalidProfile  = errors.New("invalid profile")
)

const maxInstanceNameLength = 64

type fileData struct {
	SelectedProfileID string           `json:"selectedProfileId"`
	Profiles          []domain.Profile `json:"profiles"`
}

type Service struct {
	path    string
	dataDir string
}

func NewService(dataDir string) *Service {
	return &Service{
		path:    filepath.Join(dataDir, "profiles.json"),
		dataDir: dataDir,
	}
}

func (s *Service) List() (domain.ProfileList, error) {
	data, err := s.read()
	if err != nil {
		return domain.ProfileList{}, err
	}
	return domain.ProfileList{
		SelectedProfileID: data.SelectedProfileID,
		Profiles:          data.Profiles,
	}, nil
}

func (s *Service) Get(id string) (domain.Profile, error) {
	data, err := s.read()
	if err != nil {
		return domain.Profile{}, err
	}
	for _, profile := range data.Profiles {
		if profile.ID == id {
			return profile, nil
		}
	}
	return domain.Profile{}, ErrProfileNotFound
}

func (s *Service) Create(input domain.ProfileInput, defaults domain.MemorySettings) (domain.Profile, error) {
	if input.Memory.MinMB == 0 && input.Memory.MaxMB == 0 {
		input.Memory = defaults
	}
	if err := validateInput(input); err != nil {
		return domain.Profile{}, err
	}

	data, err := s.read()
	if err != nil {
		return domain.Profile{}, err
	}

	now := time.Now().UTC().Format(time.RFC3339)
	id, err := newID()
	if err != nil {
		return domain.Profile{}, err
	}

	gameDir := strings.TrimSpace(input.GameDir)
	if gameDir == "" {
		gameDir = s.defaultGameDir(data, input.Name, "")
	}

	profile := domain.Profile{
		SoftwareRendering: input.SoftwareRendering,
		ID:                id,
		Name:              strings.TrimSpace(input.Name),
		MinecraftVersion:  strings.TrimSpace(input.MinecraftVersion),
		Loader:            normalizeLoader(input.Loader),
		GameDir:           gameDir,
		Memory:            normalizeMemory(input.Memory),
		Install: domain.InstallState{
			Status: "not-installed",
		},
		CreatedAt: now,
		UpdatedAt: now,
	}

	data.Profiles = append(data.Profiles, profile)
	if data.SelectedProfileID == "" {
		data.SelectedProfileID = id
	}
	if err := s.write(data); err != nil {
		return domain.Profile{}, err
	}
	return profile, nil
}

func (s *Service) Update(id string, input domain.ProfileInput, defaults domain.MemorySettings) (domain.Profile, error) {
	if input.Memory.MinMB == 0 && input.Memory.MaxMB == 0 {
		input.Memory = defaults
	}
	if err := validateInput(input); err != nil {
		return domain.Profile{}, err
	}

	data, err := s.read()
	if err != nil {
		return domain.Profile{}, err
	}

	for index := range data.Profiles {
		if data.Profiles[index].ID != id {
			continue
		}

		data.Profiles[index].SoftwareRendering = input.SoftwareRendering
		data.Profiles[index].Name = strings.TrimSpace(input.Name)
		if data.Profiles[index].MinecraftVersion != strings.TrimSpace(input.MinecraftVersion) {
			data.Profiles[index].JavaMajor = 0
		}
		data.Profiles[index].MinecraftVersion = strings.TrimSpace(input.MinecraftVersion)
		data.Profiles[index].Loader = normalizeLoader(input.Loader)
		data.Profiles[index].GameDir = strings.TrimSpace(input.GameDir)
		if data.Profiles[index].GameDir == "" {
			data.Profiles[index].GameDir = s.defaultGameDir(data, input.Name, id)
		}
		data.Profiles[index].Memory = normalizeMemory(input.Memory)
		data.Profiles[index].UpdatedAt = time.Now().UTC().Format(time.RFC3339)

		if err := s.write(data); err != nil {
			return domain.Profile{}, err
		}
		return data.Profiles[index], nil
	}

	return domain.Profile{}, ErrProfileNotFound
}

func (s *Service) Delete(id string) error {
	data, err := s.read()
	if err != nil {
		return err
	}

	next := data.Profiles[:0]
	found := false
	for _, profile := range data.Profiles {
		if profile.ID == id {
			found = true
			continue
		}
		next = append(next, profile)
	}
	if !found {
		return ErrProfileNotFound
	}

	data.Profiles = next
	if data.SelectedProfileID == id {
		data.SelectedProfileID = ""
		if len(data.Profiles) > 0 {
			data.SelectedProfileID = data.Profiles[0].ID
		}
	}
	return s.write(data)
}

func (s *Service) Select(id string) (domain.ProfileList, error) {
	data, err := s.read()
	if err != nil {
		return domain.ProfileList{}, err
	}
	for _, profile := range data.Profiles {
		if profile.ID == id {
			data.SelectedProfileID = id
			if err := s.write(data); err != nil {
				return domain.ProfileList{}, err
			}
			return domain.ProfileList{
				SelectedProfileID: data.SelectedProfileID,
				Profiles:          data.Profiles,
			}, nil
		}
	}
	return domain.ProfileList{}, ErrProfileNotFound
}

func (s *Service) SetJavaMajor(id string, major int) (domain.Profile, error) {
	data, err := s.read()
	if err != nil {
		return domain.Profile{}, err
	}
	for i := range data.Profiles {
		profile := &data.Profiles[i]
		if profile.ID == id {
			profile.JavaMajor = major
			profile.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
			return *profile, s.write(data)
		}
	}
	return domain.Profile{}, ErrProfileNotFound
}

func (s *Service) SetInstallState(id string, install domain.InstallState) (domain.Profile, error) {
	data, err := s.read()
	if err != nil {
		return domain.Profile{}, err
	}

	for index := range data.Profiles {
		if data.Profiles[index].ID != id {
			continue
		}
		data.Profiles[index].Install = install
		data.Profiles[index].UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		if err := s.write(data); err != nil {
			return domain.Profile{}, err
		}
		return data.Profiles[index], nil
	}

	return domain.Profile{}, ErrProfileNotFound
}

func (s *Service) TouchInstallState(id string, update func(domain.InstallState) domain.InstallState) (domain.Profile, error) {
	data, err := s.read()
	if err != nil {
		return domain.Profile{}, err
	}

	for index := range data.Profiles {
		if data.Profiles[index].ID != id {
			continue
		}
		data.Profiles[index].Install = update(data.Profiles[index].Install)
		data.Profiles[index].UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		if err := s.write(data); err != nil {
			return domain.Profile{}, err
		}
		return data.Profiles[index], nil
	}

	return domain.Profile{}, ErrProfileNotFound
}

func (s *Service) read() (fileData, error) {
	return storage.ReadJSON(s.path, fileData{Profiles: []domain.Profile{}})
}

func (s *Service) write(data fileData) error {
	if data.Profiles == nil {
		data.Profiles = []domain.Profile{}
	}
	return storage.WriteJSON(s.path, data)
}

func (s *Service) defaultGameDir(data fileData, profileName string, excludeProfileID string) string {
	baseName := instanceNameSlug(profileName)
	for suffix := 0; ; suffix++ {
		instanceName := instanceNameWithSuffix(baseName, suffix)
		gameDir := platform.ProfileGameDir(s.dataDir, instanceName)
		if gameDirUsedByAnotherProfile(data, gameDir, excludeProfileID) {
			continue
		}
		if !gameDirOwnedByProfile(data, gameDir, excludeProfileID) && pathExists(filepath.Dir(gameDir)) {
			continue
		}
		return gameDir
	}
}

func gameDirUsedByAnotherProfile(data fileData, gameDir string, excludeProfileID string) bool {
	for _, profile := range data.Profiles {
		if profile.ID == excludeProfileID {
			continue
		}
		if samePath(profile.GameDir, gameDir) {
			return true
		}
	}
	return false
}

func gameDirOwnedByProfile(data fileData, gameDir string, profileID string) bool {
	if profileID == "" {
		return false
	}
	for _, profile := range data.Profiles {
		if profile.ID == profileID && samePath(profile.GameDir, gameDir) {
			return true
		}
	}
	return false
}

func samePath(left string, right string) bool {
	left = strings.TrimSpace(left)
	right = strings.TrimSpace(right)
	if left == "" || right == "" {
		return false
	}
	return filepath.Clean(left) == filepath.Clean(right)
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func instanceNameSlug(name string) string {
	name = strings.TrimSpace(name)
	var builder strings.Builder
	lastDash := false
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			builder.WriteRune(unicode.ToLower(r))
			lastDash = false
			continue
		}
		if builder.Len() > 0 && !lastDash {
			builder.WriteByte('-')
			lastDash = true
		}
	}
	slug := strings.Trim(builder.String(), "- .")
	if slug == "" {
		slug = "profile"
	}
	return trimInstanceName(slug, maxInstanceNameLength)
}

func instanceNameWithSuffix(baseName string, suffix int) string {
	if suffix == 0 {
		return baseName
	}
	suffixText := fmt.Sprintf("-%d", suffix+1)
	return trimInstanceName(baseName, maxInstanceNameLength-len(suffixText)) + suffixText
}

func trimInstanceName(name string, maxRunes int) string {
	if maxRunes <= 0 {
		return "profile"
	}
	runes := []rune(name)
	if len(runes) > maxRunes {
		runes = runes[:maxRunes]
	}
	trimmed := strings.Trim(string(runes), "- .")
	if trimmed == "" {
		return "profile"
	}
	return trimmed
}

func validateInput(input domain.ProfileInput) error {
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return fmt.Errorf("%w: name is required", ErrInvalidProfile)
	}
	if len(name) > 80 {
		return fmt.Errorf("%w: name is too long", ErrInvalidProfile)
	}
	if strings.TrimSpace(input.MinecraftVersion) == "" {
		return fmt.Errorf("%w: minecraft version is required", ErrInvalidProfile)
	}

	loader := normalizeLoader(input.Loader)
	switch loader.Type {
	case domain.LoaderVanilla, domain.LoaderFabric, domain.LoaderQuilt, domain.LoaderForge, domain.LoaderNeoForge:
	default:
		return fmt.Errorf("%w: unsupported loader %q", ErrInvalidProfile, loader.Type)
	}

	memory := normalizeMemory(input.Memory)
	if memory.MinMB <= 0 || memory.MaxMB <= 0 {
		return fmt.Errorf("%w: memory must be positive", ErrInvalidProfile)
	}
	if memory.MaxMB < memory.MinMB {
		return fmt.Errorf("%w: max memory must be greater than or equal to min memory", ErrInvalidProfile)
	}
	return nil
}

func normalizeLoader(loader domain.LoaderConfig) domain.LoaderConfig {
	loader.Type = domain.LoaderType(strings.ToLower(strings.TrimSpace(string(loader.Type))))
	loader.Version = strings.TrimSpace(loader.Version)
	if loader.Type == "" {
		loader.Type = domain.LoaderVanilla
	}
	return loader
}

func normalizeMemory(memory domain.MemorySettings) domain.MemorySettings {
	return domain.MemorySettings{
		MinMB: memory.MinMB,
		MaxMB: memory.MaxMB,
	}
}

func newID() (string, error) {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes[:]), nil
}
