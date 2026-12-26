package lever

import (
	"fmt"
	"strings"
	"time"

	"github.com/kasyap1234/job-radar/internal/posting"
)

func normalize(job leverJob, companyName string) (posting.Posting, error) {
	id := strings.TrimSpace(job.ID)
	if id == "" {
		return posting.Posting{}, fmt.Errorf("lever: missing job ID")
	}

	p := posting.Posting{
		ExternalID:     id,
		Title:          strings.TrimSpace(job.Text),
		CompanyName:    strings.TrimSpace(companyName),
		URL:            strings.TrimSpace(job.HostedURL),
		ApplyURL:       strings.TrimSpace(job.ApplyURL),
		WorkplaceType:  mapWorkplaceType(job.WorkplaceType),
		EmploymentType: mapEmploymentType(job.Categories.Commitment),
	}

	if job.CreatedAt > 0 {
		p.PostedAt = time.UnixMilli(job.CreatedAt).UTC()
	}

	dept := strings.TrimSpace(job.Categories.Department)
	team := strings.TrimSpace(job.Categories.Team)
	switch {
	case dept != "" && team != "" && !strings.EqualFold(dept, team):
		p.Department = dept + " / " + team
	case dept != "":
		p.Department = dept
	case team != "":
		p.Department = team
	}

	if job.Description != "" {
		p.Description = job.Description
		p.DescriptionFormat = "html"
	} else if job.DescriptionPlain != "" {
		p.Description = job.DescriptionPlain
		p.DescriptionFormat = "text"
	}

	if len(job.Categories.AllLocs) > 0 {
		for _, loc := range job.Categories.AllLocs {
			loc = strings.TrimSpace(loc)
			if loc != "" {
				p.Locations = append(p.Locations, posting.Location{Raw: loc})
			}
		}
	} else if loc := strings.TrimSpace(job.Categories.Location); loc != "" {
		p.Locations = append(p.Locations, posting.Location{Raw: loc})
	}

	if err := p.Validate(); err != nil {
		return posting.Posting{}, fmt.Errorf("lever job %s: %w", id, err)
	}
	return p, nil
}

func mapWorkplaceType(raw string) posting.WorkplaceType {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "remote":
		return posting.WorkplaceRemote
	case "hybrid":
		return posting.WorkplaceHybrid
	case "onsite", "on-site":
		return posting.WorkplaceOnsite
	default:
		return posting.WorkplaceUnknown
	}
}

func mapEmploymentType(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.Contains(s, "full"):
		return "full_time"
	case strings.Contains(s, "part"):
		return "part_time"
	case strings.Contains(s, "intern"):
		return "intern"
	case strings.Contains(s, "contract"):
		return "contract"
	default:
		return ""
	}
}
