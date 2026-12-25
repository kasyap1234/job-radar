package greenhouse

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/kasyap1234/job-radar/internal/posting"
)

func normalize(job greenhouseJob, companyName string) (posting.Posting, error) {
	if job.ID <= 0 {
		return posting.Posting{}, fmt.Errorf(
			"greenhouse: invalid job ID %d",
			job.ID,
		)
	}

	p := posting.Posting{
		ExternalID:    strconv.FormatInt(job.ID, 10),
		Title:         strings.TrimSpace(job.Title),
		CompanyName:   strings.TrimSpace(companyName),
		URL:           strings.TrimSpace(job.AbsoluteURL),
		UpdatedAt:     job.UpdatedAt,
		WorkplaceType: posting.WorkplaceUnknown,
	}

	// Greenhouse returns job descriptions as HTML.
	if job.Content != "" {
		p.Description = job.Content
		p.DescriptionFormat = "html"
	}

	// Normalize department names.
	departments := make([]string, 0, len(job.Departments))

	for _, department := range job.Departments {
		name := strings.TrimSpace(department.Name)
		if name != "" {
			departments = append(departments, name)
		}
	}

	p.Department = strings.Join(departments, ", ")

	// Prefer the primary job location.
	location := strings.TrimSpace(job.Location.Name)

	if location != "" {
		p.Locations = append(p.Locations, posting.Location{
			Raw: location,
		})
	} else {
		// Fall back to office locations when the primary location is absent.
		for _, office := range job.Offices {
			name := strings.TrimSpace(office.Name)
			if name == "" {
				continue
			}

			p.Locations = append(p.Locations, posting.Location{
				Raw: name,
			})
		}
	}

	// Validate the normalized posting before returning it.
	if err := p.Validate(); err != nil {
		return posting.Posting{}, fmt.Errorf(
			"greenhouse job %d: %w",
			job.ID,
			err,
		)
	}

	return p, nil
}
