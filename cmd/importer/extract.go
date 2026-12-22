package main

import (
	"encoding/json"
	"io"
	"log/slog"
	"os"

	"github.com/haikoschol/job-hunter/internal/jobposting"
)

func extractFiles(paths []string, output io.Writer, logger *slog.Logger) int {
	encoder := json.NewEncoder(output)
	status := 0
	for _, path := range paths {
		postings, err := extractFile(path)
		if err != nil {
			logger.Error("extraction failed", "file", path, "error", err.Error())
			status = 1
		}
		if len(postings) == 0 {
			continue
		}
		if err := encoder.Encode(struct {
			File     string               `json:"file"`
			Postings []jobposting.Posting `json:"postings"`
		}{File: path, Postings: postings}); err != nil {
			logger.Error("cannot write extraction result", "error", err.Error())
			return 1
		}
	}
	return status
}

func extractFile(path string) ([]jobposting.Posting, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	postings, parseErr := jobposting.ParseHTML(file)
	closeErr := file.Close()
	if parseErr != nil {
		return postings, parseErr
	}
	return postings, closeErr
}
