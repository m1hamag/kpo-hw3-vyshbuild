package analyze

import (
	"archive/zip"
	"bytes"
	"path"
	"strings"
)

func check(filename string, contents []byte) (bool, string) {
	if len(contents) == 0 {
		return false, "Файл пуст"
	}
	if strings.EqualFold(path.Ext(filename), ".zip") {
		archive, err := zip.NewReader(bytes.NewReader(contents), int64(len(contents)))
		if err != nil {
			return false, "Не удалось прочитать ZIP-архив"
		}
		for _, entry := range archive.File {
			if entry.Mode().IsRegular() && entry.UncompressedSize64 > 0 && isSource(entry.Name) {
				return true, "В ZIP найден непустой исходник: " + entry.Name
			}
		}
		return false, "В ZIP нет непустых исходников поддерживаемых типов"
	}
	if !isSource(filename) {
		return false, "Неподдерживаемое расширение исходника"
	}
	if len(bytes.TrimSpace(contents)) == 0 {
		return false, "Исходник содержит только пробельные символы"
	}
	return true, "Загружен непустой исходник"
}

func isSource(filename string) bool {
	switch strings.ToLower(path.Ext(filename)) {
	case ".go", ".py", ".java", ".kt", ".cs", ".c", ".cpp", ".js", ".ts", ".rs":
		return true
	default:
		return false
	}
}
