package jobstore

import "time"

type Job struct {
	ID                     int64
	Title                  string
	Description            string
	EducationRequirements  string
	ExperienceRequirements string
	MinimumYearsExperience *float64
	WorkArrangement        string
	EmploymentTerm         string
	DatePosted             *time.Time
	ValidThrough           *time.Time
	StartDate              *time.Time
	ImmediateStart         *bool
	ApplicationURL         string
	Status                 string
	Employer               Employer
	Locations              []Location
	Contacts               []Contact
	EmploymentTypes        []string
	Sources                []SourcePosting
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

type Employer struct {
	ID          int64
	Name        string
	WebsiteURL  string
	LogoURL     string
	Description string
}

type Location struct {
	ID            int64
	StreetAddress string
	PostalCode    string
	Locality      string
	Region        string
	CountryCode   string
	Latitude      *float64
	Longitude     *float64
}

type Contact struct {
	ID    int64
	Name  string
	Email string
	Phone string
}

type SourceKey struct {
	BaseURL    string
	ExternalID string
	URL        string
}

type SourcePosting struct {
	SourceKey
	ID          int64
	SourceID    int64
	Name        string
	Status      string
	FirstSeenAt time.Time
	LastSeenAt  time.Time
}
