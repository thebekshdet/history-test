package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// fetchDataIfMissing нужен для хостинга: набор данных нельзя класть в GitHub,
// поэтому на сервере его скачивают с публичной страницы хакатона.
// Если data/events.json уже есть или DATA_URL не задан, ничего не делает.
func fetchDataIfMissing(dir string) {
	url := os.Getenv("DATA_URL")
	if url == "" {
		return
	}
	if _, err := os.Stat(filepath.Join(dir, "events.json")); err == nil {
		return
	}
	log.Println("data/events.json нет, скачиваю набор:", url)
	if err := downloadData(url, dir); err != nil {
		log.Fatal("не получилось скачать набор данных: ", err)
	}
}

func downloadData(url, dir string) error {
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("ответ %s", resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 50<<20))
	if err != nil {
		return err
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	n := 0
	for _, f := range zr.File {
		// берём только имя файла: пути внутри архива не выпускают за пределы data
		name := path.Base(f.Name)
		if f.FileInfo().IsDir() || !(strings.HasSuffix(name, ".json") || name == "README.md") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		b, err := io.ReadAll(io.LimitReader(rc, 20<<20))
		rc.Close()
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			return err
		}
		n++
	}
	log.Printf("набор данных скачан: %d файлов", n)
	return nil
}
