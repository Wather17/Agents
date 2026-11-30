package installer

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const (
	memoryStart = "<!-- agents:memory:start -->"
	memoryEnd   = "<!-- agents:memory:end -->"
	backupsDir  = ".agent-init-backups"
)

type memoryBlock struct {
	start, end int
}

func findMemoryBlock(content []byte) (memoryBlock, error) {
	block := memoryBlock{start: -1, end: -1}
	for offset := 0; offset < len(content); {
		line, _, newline := bytes.Cut(content[offset:], []byte("\n"))
		next := offset + len(line)
		if newline {
			next++
		}
		switch string(bytes.TrimSuffix(line, []byte("\r"))) {
		case memoryStart:
			if block.start != -1 {
				return block, fmt.Errorf("duplicate start marker in project memory")
			}
			block.start = next
		case memoryEnd:
			if block.end != -1 {
				return block, fmt.Errorf("duplicate end marker in project memory")
			}
			block.end = offset
		}
		offset = next
	}
	if block.start == -1 && block.end == -1 {
		return block, nil
	}
	if block.start == -1 || block.end < block.start {
		return block, fmt.Errorf("project memory markers are incomplete or out of order")
	}
	return block, nil
}

type preparedFile struct {
	content      []byte
	original     []byte
	exists       bool
	identical    bool
	prompt       bool
	legacyPrompt bool
}

func prepareFile(path string, content []byte, prompt bool) (preparedFile, error) {
	file := preparedFile{content: content, prompt: prompt}
	original, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return file, nil
	}
	if err != nil {
		return file, err
	}
	file.exists = true
	if prompt {
		file.original = original
		current, err := findMemoryBlock(original)
		if err != nil {
			return file, err
		}
		if current.start == -1 {
			file.legacyPrompt = true
		} else {
			updated, err := findMemoryBlock(content)
			if err != nil {
				return file, fmt.Errorf("invalid embedded prompt: %w", err)
			}
			if updated.start == -1 {
				return file, fmt.Errorf("embedded prompt is missing the project memory block")
			}
			notes := original[current.start:current.end]
			file.content = bytes.Join([][]byte{content[:updated.start], notes, content[updated.end:]}, nil)
		}
	}
	file.identical = bytes.Equal(original, file.content)
	return file, nil
}

func (file preparedFile) write(root, path string, mode os.FileMode) (string, error) {
	if !file.prompt || !file.exists {
		return "", os.WriteFile(path, file.content, mode)
	}

	destination, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(destination)
	if err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(destination), ".agent-init-prompt-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(info.Mode().Perm()); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := writeAndClose(tmp, file.content); err != nil {
		return "", err
	}

	current, err := os.ReadFile(destination)
	if err != nil {
		return "", err
	}
	if !bytes.Equal(current, file.original) {
		return "", fmt.Errorf("prompt changed while preparing its update")
	}

	backup := ""
	if file.legacyPrompt {
		backup, err = savePromptBackup(root, path, file.original)
		if err != nil {
			return "", fmt.Errorf("saving previous prompt: %w", err)
		}
	}
	if err := os.Rename(tmp.Name(), destination); err != nil {
		if backup != "" {
			return backup, fmt.Errorf("%w (previous prompt is also available in %s)", err, backup)
		}
		return "", err
	}
	return backup, nil
}

func savePromptBackup(root, path string, original []byte) (string, error) {
	dir := filepath.Join(root, backupsDir)
	if err := os.Mkdir(dir, 0o700); err != nil && !os.IsExist(err) {
		return "", err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%q must be a local directory", dir)
	}
	file, err := os.CreateTemp(dir, filepath.Base(path)+"-*.bak")
	if err != nil {
		return "", err
	}
	if err := writeAndClose(file, original); err != nil {
		return "", errors.Join(err, os.Remove(file.Name()))
	}
	return file.Name(), nil
}

func writeAndClose(file *os.File, content []byte) error {
	_, writeErr := file.Write(content)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	return errors.Join(writeErr, file.Close())
}
