package jobposting

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"strings"
	"time"

	"golang.org/x/net/html"
)

func ParseHTML(r io.Reader) ([]Posting, error) {
	z := html.NewTokenizer(r)
	z.SetMaxBuf(16 << 20)
	var postings []Posting
	var problems []error
	blocks := 0
	for {
		switch z.Next() {
		case html.ErrorToken:
			if err := z.Err(); err != io.EOF {
				problems = append(problems, fmt.Errorf("read HTML: %w", err))
			}
			if len(postings) == 0 && len(problems) == 0 {
				problems = append(problems, errors.New("no supported JobPosting found in application/ld+json script blocks"))
			}
			return postings, errors.Join(problems...)
		case html.StartTagToken:
			if !isJSONLD(z.Token()) {
				continue
			}
			blocks++
			if z.Next() != html.TextToken {
				problems = append(problems, fmt.Errorf("JSON-LD block %d: empty or unreadable script", blocks))
				continue
			}
			found, err := parseNodes(z.Text(), fmt.Sprintf("JSON-LD block %d", blocks), 0)
			postings = append(postings, found...)
			if err != nil {
				problems = append(problems, err)
			}
		}
	}
}

func isJSONLD(token html.Token) bool {
	if token.Data != "script" {
		return false
	}
	for _, attr := range token.Attr {
		if attr.Key == "type" {
			mediaType, _, err := mime.ParseMediaType(attr.Val)
			return err == nil && mediaType == "application/ld+json"
		}
	}
	return false
}

func parseNodes(data []byte, path string, depth int) ([]Posting, error) {
	if depth > 64 {
		return nil, fmt.Errorf("%s: JSON-LD nesting exceeds 64 levels", path)
	}
	data = bytes.TrimSpace(data)
	var validated json.RawMessage
	if err := json.Unmarshal(data, &validated); err != nil {
		return nil, fmt.Errorf("%s: invalid JSON: %w", path, err)
	}
	if data[0] == '[' {
		var nodes []json.RawMessage
		if err := json.Unmarshal(data, &nodes); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		var postings []Posting
		var problems []error
		for i, node := range nodes {
			found, err := parseNodes(node, fmt.Sprintf("%s[%d]", path, i+1), depth+1)
			postings = append(postings, found...)
			if err != nil {
				problems = append(problems, err)
			}
		}
		return postings, errors.Join(problems...)
	}
	if data[0] != '{' {
		return nil, fmt.Errorf("%s: expected a JSON-LD object or array", path)
	}
	var node struct {
		Type  json.RawMessage `json:"@type"`
		Graph json.RawMessage `json:"@graph"`
	}
	if err := json.Unmarshal(data, &node); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var types values[string]
	if len(node.Type) != 0 {
		if err := json.Unmarshal(node.Type, &types); err != nil {
			return nil, fmt.Errorf("%s: @type: %w", path, err)
		}
	}
	var postings []Posting
	var problems []error
	for _, name := range types {
		if name != "JobPosting" && name != "http://schema.org/JobPosting" && name != "https://schema.org/JobPosting" {
			continue
		}
		posting, err := parsePosting(data)
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: JobPosting: %w", path, err))
		} else {
			postings = append(postings, posting)
		}
		break
	}
	if len(node.Graph) != 0 {
		found, err := parseNodes(node.Graph, path+".@graph", depth+1)
		postings = append(postings, found...)
		if err != nil {
			problems = append(problems, err)
		}
	}
	return postings, errors.Join(problems...)
}

func parsePosting(data []byte) (Posting, error) {
	var source struct {
		Title              string          `json:"title"`
		HiringOrganization *Organization   `json:"hiringOrganization"`
		DatePosted         string          `json:"datePosted"`
		ValidThrough       string          `json:"validThrough"`
		URL                string          `json:"url"`
		EmploymentTypes    json.RawMessage `json:"employmentType"`
		Locations          json.RawMessage `json:"jobLocation"`
		Description        string          `json:"description"`
	}
	if err := json.Unmarshal(data, &source); err != nil {
		return Posting{}, fmt.Errorf("unsupported field value: %w", err)
	}
	var employmentTypes values[string]
	if len(source.EmploymentTypes) != 0 {
		if err := json.Unmarshal(source.EmploymentTypes, &employmentTypes); err != nil {
			return Posting{}, fmt.Errorf("unsupported field value for employmentType: %w", err)
		}
	}
	var locations values[Location]
	if len(source.Locations) != 0 {
		if err := json.Unmarshal(source.Locations, &locations); err != nil {
			return Posting{}, fmt.Errorf("unsupported field value for jobLocation: %w", err)
		}
	}
	if strings.TrimSpace(source.Title) == "" {
		return Posting{}, errors.New("title is missing or empty")
	}
	if source.HiringOrganization != nil && strings.TrimSpace(source.HiringOrganization.Name) == "" {
		return Posting{}, errors.New("hiringOrganization needs an inline name; references are not supported")
	}
	for _, field := range []struct{ name, value string }{
		{"datePosted", source.DatePosted}, {"validThrough", source.ValidThrough},
	} {
		if field.value == "" {
			continue
		}
		if _, err := time.Parse(time.DateOnly, field.value); err != nil {
			if _, err := time.Parse(time.RFC3339, field.value); err != nil {
				return Posting{}, fmt.Errorf("%s must be an ISO date or RFC3339 timestamp", field.name)
			}
		}
	}
	for i, location := range locations {
		if location.Address == nil && strings.TrimSpace(location.Name) == "" {
			return Posting{}, fmt.Errorf("jobLocation item %d needs an inline address or name; references are not supported", i+1)
		}
	}
	description, err := descriptionText(source.Description)
	if err != nil {
		return Posting{}, fmt.Errorf("description: %w", err)
	}
	return Posting{
		Title: source.Title, HiringOrganization: source.HiringOrganization,
		DatePosted: source.DatePosted, ValidThrough: source.ValidThrough, URL: source.URL,
		EmploymentTypes: employmentTypes, Locations: locations,
		DescriptionText: description,
		RawJSONLD:       bytes.Clone(data),
	}, nil
}
