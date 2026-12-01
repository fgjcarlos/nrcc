package service

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/dop251/goja"
)

const (
	localLibraryMaxBytes        = 32 << 20
	localLibraryMaxArchiveBytes = localLibraryMaxBytes + 1<<20
	localLibraryMaxFiles        = 256
	localLibraryMaxPath         = 512
)

// LocalLibraryInput describes a local file, directory, or ZIP upload. EntryPoint
// is an optional slash-separated path relative to the uploaded library.
type LocalLibraryInput struct {
	Alias      string
	SourcePath string
	EntryPoint string
}

// LocalLibraryStage is a staged, validated tree suitable for a later apply step.
type LocalLibraryStage struct {
	Directory  string
	EntryPoint string
	FileCount  int
	TotalBytes int64
}

type librarySourceFile struct {
	name string
	size int64
	open func() (io.ReadCloser, error)
}

type libraryInspection struct {
	files []librarySourceFile
	close func() error
}

var localLibraryExtensions = map[string]bool{".js": true, ".cjs": true, ".mjs": true, ".json": true}

// StageLocalLibrary validates and copies one input into a fresh staging
// directory. It never executes uploaded source or changes live library state.
func StageLocalLibrary(input LocalLibraryInput, stagingRoot string) (_ *LocalLibraryStage, err error) {
	if input.SourcePath == "" || stagingRoot == "" {
		return nil, errors.New("source and staging directory are required")
	}
	if !isLocalLibraryIdentifier(input.Alias) {
		return nil, fmt.Errorf("invalid local library alias: %q", input.Alias)
	}
	if _, err := goja.Compile("alias.js", "var "+input.Alias+";", false); err != nil {
		return nil, fmt.Errorf("invalid local library alias: %q", input.Alias)
	}
	inspection, err := inspectLocalLibrary(input.SourcePath)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(stagingRoot, 0o700); err != nil {
		return nil, fmt.Errorf("create staging directory: %w", err)
	}
	dir, err := os.MkdirTemp(stagingRoot, "local-library-")
	if err != nil {
		return nil, fmt.Errorf("create staging area: %w", err)
	}
	committed := false
	defer func() {
		if closeErr := inspection.close(); closeErr != nil {
			if err == nil {
				err = fmt.Errorf("close library source: %w", closeErr)
			}
			committed = false
		}
		if !committed {
			_ = os.RemoveAll(dir)
		}
	}()
	staged := make([]librarySourceFile, 0, len(inspection.files))
	var total int64
	for _, source := range inspection.files {
		relative := filepath.FromSlash(source.name)
		if !filepath.IsLocal(relative) || filepath.Clean(relative) == "." {
			return nil, fmt.Errorf("%w: %q", errLocalLibraryEscape, source.name)
		}
		target := filepath.Join(dir, relative)
		if contained, err := filepath.Rel(dir, target); err != nil || !filepath.IsLocal(contained) || contained == "." {
			return nil, fmt.Errorf("%w: %q", errLocalLibraryEscape, source.name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return nil, fmt.Errorf("create staged path: %w", err)
		}
		in, err := source.open()
		if err != nil {
			return nil, fmt.Errorf("read %q: %w", source.name, err)
		}
		// #nosec G304 -- target is the fresh staging directory joined with a name proven local by filepath.IsLocal and re-checked against dir with filepath.Rel.
		out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			_ = in.Close()
			return nil, fmt.Errorf("create staged file: %w", err)
		}
		n, copyErr := io.Copy(out, io.LimitReader(in, source.size+1))
		closeInErr, closeOutErr := in.Close(), out.Close()
		if copyErr != nil || closeInErr != nil || closeOutErr != nil || n != source.size {
			return nil, fmt.Errorf("copy %q: size mismatch or I/O error", source.name)
		}
		total += n
		name := source.name
		staged = append(staged, librarySourceFile{name, n, func() (io.ReadCloser, error) {
			// #nosec G304 -- reads back a file this function just staged inside dir.
			return os.Open(filepath.Join(dir, filepath.FromSlash(name)))
		}})
	}
	entry, err := selectLibraryEntry(staged, input.EntryPoint)
	if err != nil {
		return nil, err
	}
	if err := validateLibrarySyntax(dir, entry); err != nil {
		return nil, err
	}
	committed = true
	return &LocalLibraryStage{Directory: dir, EntryPoint: entry, FileCount: len(staged), TotalBytes: total}, nil
}

func inspectLocalLibrary(source string) (*libraryInspection, error) {
	info, err := os.Lstat(source)
	if err != nil {
		return nil, fmt.Errorf("inspect source: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("source must not be a symlink")
	}
	inspection := &libraryInspection{}
	var root *os.Root
	switch {
	case info.IsDir():
		root, err = os.OpenRoot(source)
		if err != nil {
			return nil, fmt.Errorf("open source directory: %w", err)
		}
		inspection.close = root.Close
		err = filepath.WalkDir(source, func(full string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if full == source {
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("symlink not allowed: %s", d.Name())
			}
			if d.IsDir() {
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				return err
			}
			if !fi.Mode().IsRegular() {
				return fmt.Errorf("non-regular file not allowed: %s", d.Name())
			}
			rel, err := filepath.Rel(source, full)
			if err != nil {
				return err
			}
			name := filepath.ToSlash(rel)
			if err := validateLibraryPath(name); err != nil {
				return err
			}
			if len(inspection.files) == localLibraryMaxFiles {
				return errors.New("library file count exceeds limit")
			}
			relative := filepath.FromSlash(name)
			inspection.files = append(inspection.files, librarySourceFile{name, fi.Size(), func() (io.ReadCloser, error) { return root.Open(relative) }})
			return nil
		})
	case info.Mode().IsRegular() && strings.EqualFold(filepath.Ext(source), ".zip"):
		inspection, err = inspectLibraryZIP(source)
	case info.Mode().IsRegular():
		name := "library" + strings.ToLower(filepath.Ext(source))
		if err := validateLibraryPath(name); err != nil {
			return nil, err
		}
		// #nosec G304 -- caller-supplied library path; Lstat above rejected symlinks and non-regular files.
		file, err := os.Open(source)
		if err != nil {
			return nil, err
		}
		inspection.close = file.Close
		inspection.files = []librarySourceFile{{name, info.Size(), func() (io.ReadCloser, error) { return io.NopCloser(file), nil }}}
	default:
		return nil, errors.New("source must be a regular file or directory")
	}
	if err != nil {
		if inspection != nil && inspection.close != nil {
			_ = inspection.close()
		}
		return nil, fmt.Errorf("inspect library: %w", err)
	}
	if len(inspection.files) == 0 || len(inspection.files) > localLibraryMaxFiles {
		if inspection.close != nil {
			_ = inspection.close()
		}
		return nil, errors.New("library file count is outside allowed limits")
	}
	sort.Slice(inspection.files, func(i, j int) bool { return inspection.files[i].name < inspection.files[j].name })
	var total int64
	for _, f := range inspection.files {
		if f.size < 0 || f.size > localLibraryMaxBytes || total > localLibraryMaxBytes-f.size {
			if inspection.close != nil {
				_ = inspection.close()
			}
			return nil, errors.New("library exceeds size limit")
		}
		total += f.size
	}
	return inspection, nil
}

func inspectLibraryZIP(source string) (*libraryInspection, error) {
	// #nosec G304 -- caller-supplied archive path; inspectLocalLibrary already Lstat-validated it as a regular non-symlink .zip file.
	f, err := os.Open(source)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if st.Size() > localLibraryMaxArchiveBytes {
		_ = f.Close()
		return nil, errors.New("compressed archive size limit exceeded")
	}
	zr, err := zip.NewReader(f, st.Size())
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if len(zr.File) > localLibraryMaxFiles {
		_ = f.Close()
		return nil, errors.New("library file count exceeds limit")
	}
	inspection := &libraryInspection{close: f.Close, files: make([]librarySourceFile, 0, len(zr.File))}
	for _, zf := range zr.File {
		name := strings.TrimSuffix(zf.Name, "/")
		if err := validateLibraryPathOnly(name); err != nil {
			_ = f.Close()
			return nil, err
		}
		if zf.FileInfo().IsDir() {
			continue
		}
		if err := validateLibraryPath(name); err != nil {
			_ = f.Close()
			return nil, err
		}
		if !filepath.IsLocal(filepath.FromSlash(name)) || filepath.Clean(name) == "." {
			_ = f.Close()
			return nil, fmt.Errorf("%w: %q", errLocalLibraryEscape, name)
		}
		if !zf.Mode().IsRegular() {
			_ = f.Close()
			return nil, fmt.Errorf("non-regular ZIP member: %q", name)
		}
		if zf.UncompressedSize64 > localLibraryMaxBytes {
			_ = f.Close()
			return nil, errors.New("library exceeds size limit")
		}
		member := zf
		inspection.files = append(inspection.files, librarySourceFile{name, int64(zf.UncompressedSize64), func() (io.ReadCloser, error) {
			return member.Open()
		}})
	}
	return inspection, nil
}

func validateLibraryPath(name string) error {
	if err := validateLibraryPathOnly(name); err != nil {
		return err
	}
	if !allowedLibraryFile(name) {
		return fmt.Errorf("unsupported file extension: %q", name)
	}
	return nil
}

func validateLibraryPathOnly(name string) error {
	if len(name) == 0 || len(name) > localLibraryMaxPath || strings.ContainsAny(name, "\\\x00") || strings.HasPrefix(name, "/") || path.IsAbs(name) {
		return fmt.Errorf("unsafe library path: %q", name)
	}
	clean := path.Clean(name)
	if clean != name || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || (len(name) >= 2 && name[1] == ':') {
		return fmt.Errorf("unsafe library path: %q", name)
	}
	return nil
}

func allowedLibraryFile(name string) bool {
	return strings.EqualFold(filepath.Base(name), "package.json") || localLibraryExtensions[strings.ToLower(filepath.Ext(name))]
}

func selectLibraryEntry(files []librarySourceFile, explicit string) (string, error) {
	byName := make(map[string]librarySourceFile, len(files))
	for _, f := range files {
		byName[f.name] = f
	}
	if explicit != "" {
		if err := validateLibraryPath(explicit); err != nil {
			return "", err
		}
		if !isJavaScriptLibraryEntry(explicit) {
			return "", errors.New("entry point must be a JavaScript file")
		}
		if _, ok := byName[explicit]; !ok {
			return "", fmt.Errorf("entry point %q not found", explicit)
		}
		return explicit, nil
	}
	if pkg, ok := byName["package.json"]; ok {
		if pkg.size > 1<<20 {
			return "", errors.New("package.json exceeds size limit")
		}
		r, err := pkg.open()
		if err != nil {
			return "", err
		}
		data, readErr := io.ReadAll(io.LimitReader(r, (1<<20)+1))
		closeErr := r.Close()
		if readErr != nil || closeErr != nil {
			return "", errors.New("read package.json")
		}
		var manifest struct {
			Main string `json:"main"`
		}
		if err := json.Unmarshal(data, &manifest); err != nil {
			return "", fmt.Errorf("invalid package.json: %w", err)
		}
		if manifest.Main != "" {
			main := strings.TrimPrefix(manifest.Main, "./")
			if err := validateLibraryPath(main); err != nil {
				return "", fmt.Errorf("invalid package main: %w", err)
			}
			if !isJavaScriptLibraryEntry(main) {
				return "", errors.New("package main must be a JavaScript file")
			}
			if _, ok := byName[main]; !ok {
				return "", fmt.Errorf("package main %q not found", main)
			}
			return main, nil
		}
	}
	if _, ok := byName["index.js"]; ok {
		return "index.js", nil
	}
	var candidates []string
	for _, f := range files {
		if isJavaScriptLibraryEntry(f.name) {
			candidates = append(candidates, f.name)
		}
	}
	if len(candidates) == 1 {
		return candidates[0], nil
	}
	return "", errors.New("entry point not found; choose a JavaScript file")
}

func isLocalLibraryIdentifier(name string) bool {
	for i, r := range name {
		if i == 0 {
			if r != '$' && r != '_' && !unicode.IsLetter(r) && !unicode.Is(unicode.Nl, r) && !unicode.Is(unicode.Properties["Other_ID_Start"], r) {
				return false
			}
			continue
		}
		if r != '$' && r != '_' && r != '\u200c' && r != '\u200d' && !unicode.IsLetter(r) && !unicode.Is(unicode.Nl, r) &&
			!unicode.Is(unicode.Mn, r) && !unicode.Is(unicode.Mc, r) && !unicode.Is(unicode.Nd, r) && !unicode.Is(unicode.Pc, r) &&
			!unicode.Is(unicode.Properties["Other_ID_Start"], r) && !unicode.Is(unicode.Properties["Other_ID_Continue"], r) {
			return false
		}
	}
	return name != ""
}

func isJavaScriptLibraryEntry(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".js", ".cjs", ".mjs":
		return true
	default:
		return false
	}
}

func validateLibrarySyntax(stagingRoot, entryPoint string) error {
	relative := filepath.FromSlash(entryPoint)
	if !filepath.IsLocal(relative) || filepath.Clean(relative) == "." {
		return fmt.Errorf("%w: %q", errLocalLibraryEscape, entryPoint)
	}
	file := filepath.Join(stagingRoot, relative)
	if contained, err := filepath.Rel(stagingRoot, file); err != nil || !filepath.IsLocal(contained) || contained == "." {
		return fmt.Errorf("%w: %q", errLocalLibraryEscape, entryPoint)
	}
	if node, err := exec.LookPath("node"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		// #nosec G204 -- node comes from exec.LookPath and the only variable argument is the already validated staged entry path.
		cmd := exec.CommandContext(ctx, node, "--check", file)
		out, err := cmd.CombinedOutput()
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return fmt.Errorf("JavaScript syntax check timed out: %w", ctx.Err())
		}
		if cmd.ProcessState == nil {
			return fmt.Errorf("run JavaScript syntax check: %w", err)
		}
		message := strings.TrimSpace(string(out))
		if message == "" {
			return errors.New("invalid JavaScript entry point")
		}
		return fmt.Errorf("invalid JavaScript entry point: %s", message)
	}
	if strings.EqualFold(filepath.Ext(file), ".mjs") {
		return errors.New("cannot validate ESM entry point: node is unavailable")
	}
	// #nosec G304 -- file is the staging root joined with an entry point proven local by filepath.IsLocal and re-checked with filepath.Rel.
	source, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if _, err := goja.Compile(file, string(source), false); err != nil {
		return fmt.Errorf("invalid JavaScript entry point: %w", err)
	}
	return nil
}
