package jobposting

import (
	"bytes"
	"encoding/json"
	"fmt"
)

type Posting struct {
	Title              string          `json:"title"`
	HiringOrganization *Organization   `json:"hiringOrganization,omitempty"`
	DatePosted         string          `json:"datePosted,omitempty"`
	ValidThrough       string          `json:"validThrough,omitempty"`
	URL                string          `json:"url,omitempty"`
	EmploymentTypes    []string        `json:"employmentType,omitempty"`
	Locations          []Location      `json:"jobLocation,omitempty"`
	DescriptionText    string          `json:"descriptionText,omitempty"`
	RawJSONLD          json.RawMessage `json:"rawJSONLD"`
}

type Organization struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
	Logo string `json:"logo,omitempty"`
}

type Location struct {
	Name    string         `json:"name,omitempty"`
	Address *PostalAddress `json:"address,omitempty"`
}

type PostalAddress struct {
	StreetAddress string `json:"streetAddress,omitempty"`
	PostalCode    string `json:"postalCode,omitempty"`
	Locality      string `json:"addressLocality,omitempty"`
	Region        string `json:"addressRegion,omitempty"`
	Country       string `json:"addressCountry,omitempty"`
}

type values[T any] []T

func (v *values[T]) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if bytes.Equal(data, []byte("null")) {
		*v = nil
		return nil
	}
	if len(data) > 0 && data[0] == '[' {
		var items []json.RawMessage
		if err := json.Unmarshal(data, &items); err != nil {
			return err
		}
		result := make([]T, 0, len(items))
		for i, item := range items {
			if bytes.Equal(bytes.TrimSpace(item), []byte("null")) {
				return fmt.Errorf("item %d must not be null", i+1)
			}
			var value T
			if err := json.Unmarshal(item, &value); err != nil {
				return fmt.Errorf("item %d: %w", i+1, err)
			}
			result = append(result, value)
		}
		*v = result
		return nil
	}
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	*v = []T{value}
	return nil
}
