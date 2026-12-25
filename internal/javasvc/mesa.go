package javasvc

import (
	"crypto/sha256"
	"debug/pe"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const MesaSupported = runtime.GOOS == "windows" && runtime.GOARCH == "amd64"

var mesaFiles = [...]string{"opengl32.dll", "libgallium_wgl.dll"}

// Windows looks next to java.exe for OpenGL. Never install Mesa in the
// default JRE, since that would also change other profiles and servers.
func (s *Service) mesaPaths(major int, javaPath string) (root, relative string, err error) {
	base := filepath.Join(s.dataDir, "runtimes", fmt.Sprintf("temurin-%d", major))
	current := filepath.Join(base, "current")
	relative, err = filepath.Rel(current, javaPath)
	if err != nil || !filepath.IsLocal(relative) || !strings.EqualFold(filepath.Base(relative), "java.exe") {
		return "", "", fmt.Errorf("install Java %d through Power Mine to use Mesa", major)
	}
	// A replacement JRE must not silently reuse a copy of an earlier build.
	release, err := os.ReadFile(filepath.Join(current, "release"))
	if err != nil {
		return "", "", err
	}
	info, err := os.Stat(javaPath)
	if err != nil {
		return "", "", err
	}
	hash := sha256.Sum256(release)
	stamp := fmt.Sprintf("mesa-%x-%d", hash[:8], info.ModTime().UnixNano())
	return filepath.Join(base, stamp), relative, nil
}

func (s *Service) MesaJava(major int, javaPath string) (string, error) {
	root, relative, err := s.mesaPaths(major, javaPath)
	if err != nil {
		return "", err
	}
	path := filepath.Join(root, relative)
	for _, name := range []string{path, filepath.Join(filepath.Dir(path), mesaFiles[0]), filepath.Join(filepath.Dir(path), mesaFiles[1])} {
		if info, err := os.Lstat(name); err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return "", fmt.Errorf("set up Mesa for Java %d in profile settings or select System graphics", major)
		}
	}
	return path, nil
}

func copyMesaLibrary(source, destination string) error {
	info, err := os.Lstat(source)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 256<<20 {
		return fmt.Errorf("select the Mesa x64 folder containing opengl32.dll and libgallium_wgl.dll")
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	header, err := pe.NewFile(in)
	if err != nil || header.Machine != pe.IMAGE_FILE_MACHINE_AMD64 || header.Characteristics&pe.IMAGE_FILE_DLL == 0 {
		return fmt.Errorf("%s is not a Windows x64 DLL", filepath.Base(source))
	}
	defer header.Close()
	if _, ok := header.OptionalHeader.(*pe.OptionalHeader64); !ok {
		return fmt.Errorf("%s is not a Windows x64 DLL", filepath.Base(source))
	}
	out, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	closeErr := out.Close()
	if err != nil {
		return err
	}
	return closeErr
}

// InstallMesa is called only after an explicit selection in the native folder
// picker. Only the two named libraries are imported from the selected folder.
func (s *Service) InstallMesa(major int, javaPath, source string) error {
	root, relative, err := s.mesaPaths(major, javaPath)
	if err != nil {
		return err
	}
	base := filepath.Dir(root)
	lock, err := os.OpenFile(filepath.Join(base, ".install.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := lockInstall(lock); err != nil {
		return err
	}
	temp, err := os.MkdirTemp(base, ".mesa-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	bin := filepath.Dir(filepath.Join(temp, relative))
	if err := os.MkdirAll(bin, 0755); err != nil {
		return err
	}
	for _, name := range mesaFiles {
		existing := filepath.Join(base, "current", filepath.Dir(relative), name)
		if _, err := os.Lstat(existing); !os.IsNotExist(err) {
			return fmt.Errorf("move %s out of the default Java bin folder before setting up Mesa", name)
		}
		if err := copyMesaLibrary(filepath.Join(source, name), filepath.Join(bin, name)); err != nil {
			return err
		}
	}
	if err := os.CopyFS(temp, os.DirFS(filepath.Join(base, "current"))); err != nil {
		return fmt.Errorf("could not create a separate Java runtime for Mesa: %w", err)
	}
	// A running game may hold the old copy open on Windows.
	backup := temp + ".old"
	_, err = os.Stat(root)
	replace := err == nil
	if replace {
		if err := os.Rename(root, backup); err != nil {
			return fmt.Errorf("close games using Mesa before replacing it: %w", err)
		}
	}
	if err := os.Rename(temp, root); err != nil {
		if replace {
			if restoreErr := os.Rename(backup, root); restoreErr != nil {
				return fmt.Errorf("restore previous Mesa runtime from %s: %w", backup, restoreErr)
			}
		}
		return err
	}
	if replace {
		return os.RemoveAll(backup)
	}
	return nil
}
