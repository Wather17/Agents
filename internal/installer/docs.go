package installer

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/Wather17/Agents/internal/git"
	"github.com/Wather17/Agents/internal/templates"
)

func bootstrapDocs(targetPath string) (string, bool, error) {
	const index = "docs/README.md"

	docs := filepath.Join(targetPath, "docs")
	if _, err := os.Lstat(docs); err == nil {
		return "", false, nil
	} else if !os.IsNotExist(err) {
		return "", false, err
	}

	if git.IsRepository(targetPath) {
		ignored, err := git.IsIgnored(targetPath, index)
		if err != nil || ignored {
			return "", false, err
		}
	}

	content, err := templates.Read("files/" + index)
	if err != nil {
		return "", false, err
	}
	if err := os.Mkdir(docs, 0o755); err != nil {
		if os.IsExist(err) {
			return "", false, nil
		}
		return "", false, err
	}

	path := filepath.Join(targetPath, filepath.FromSlash(index))
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if os.IsExist(err) {
			return "", false, nil
		}
		_ = os.Remove(docs)
		return "", false, err
	}
	_, writeErr := file.Write(content)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return "", false, errors.Join(err, os.Remove(path), os.Remove(docs))
	}
	return path, true, nil
}
