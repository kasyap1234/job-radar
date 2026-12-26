package ashby

import (
	"fmt"
	"strings"

	"github.com/kasyap1234/job-radar/internal/posting"
)

func normalize(job ashbyJob, companyName string) (posting.Posting, error) {
	id := strings.TrimSpace(job.ID)
	if id == "" {
		return posting.Posting{}, fmt.Errorf("ashby: missing job ID")
	}

	p := posting.Posting{
		ExternalID:     id,
		Title:          strings.TrimSpace(job.Title),
		CompanyName:    strings.TrimSpace(companyName),
		URL:            strings.TrimSpace(job.JobURL),
		ApplyURL:       strings.TrimSpace(job.ApplyURL),
		WorkplaceType:  mapWorkplaceType(job.WorkplaceType, job.IsRemote),
		EmploymentType: mapEmploymentType(job.EmploymentType),
		PostedAt:       job.PublishedAt.UTC(),
	}
	if job.PublishedAt.IsZero() {
		p.PostedAt = job.PublishedAt
	}

	dept := strings.TrimSpace(job.Department)
	team := strings.TrimSpace(job.Team)
	switch {
	case dept != "" && team != "" && !strings.EqualFold(dept, team):
		p.Department = dept + " / " + team
	case dept != "":
		p.Department = dept
	case team != "":
		p.Department = team
	}

	if job.DescriptionHTML != "" {
		p.Description = job.DescriptionHTML
		p.DescriptionFormat = "html"
	} else if job.DescriptionPlain != "" {
		p.Description = job.DescriptionPlain
		p.DescriptionFormat = "text"
	}

	if loc := strings.TrimSpace(job.Location); loc != "" {
		p.Locations = append(p.Locations, posting.Location{
			Raw:    loc,
			Remote: p.WorkplaceType == posting.WorkplaceRemote,
		})
	}
	for _, sec := range job.SecondaryLocations {
		if loc := strings.TrimSpace(sec.Location); loc != "" {
			p.Locations = append(p.Locations, posting.Location{Raw: loc})
		}
	}

	if comp := mapCompensation(job.Compensation); comp != nil {
		p.Compensation = comp
	}

	if err := p.Validate(); err != nil {
		return posting.Posting{}, fmt.Errorf("ashby job %s: %w", id, err)
	}
	return p, nil
}

func mapWorkplaceType(raw string, isRemote *bool) posting.WorkplaceType {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "remote":
		return posting.WorkplaceRemote
	case "hybrid":
		return posting.WorkplaceHybrid
	case "onsite", "on-site":
		return posting.WorkplaceOnsite
	}
	if isRemote != nil && *isRemote {
		return posting.WorkplaceRemote
	}
	return posting.WorkplaceUnknown
}

func mapEmploymentType(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "fulltime", "full_time", "full-time":
		return "full_time"
	case "parttime", "part_time", "part-time":
		return "part_time"
	case "intern", "internship":
		return "intern"
	case "contract", "contractor":
		return "contract"
	default:
		return ""
	}
}

func mapCompensation(block *ashbyCompensationBlock) *posting.Compensation {
	if block == nil {
		return nil
	}
	for _, c := range block.SummaryComponents {
		if strings.EqualFold(c.CompensationType, "Salary") && (c.MinValue > 0 || c.MaxValue > 0) {
			return &posting.Compensation{
				Currency: strings.ToUpper(strings.TrimSpace(c.CurrencyCode)),
				Min:      c.MinValue,
				Max:      c.MaxValue,
				Period:   mapInterval(c.Interval),
				Raw:      strings.TrimSpace(block.CompensationTierSummary),
			}
		}
	}
	if raw := strings.TrimSpace(block.CompensationTierSummary); raw != "" {
		return &posting.Compensation{Raw: raw}
	}
	return nil
}

func mapInterval(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1 year", "year", "yearly", "annual":
		return "year"
	case "1 month", "month", "monthly":
		return "month"
	case "1 hour", "hour", "hourly":
		return "hour"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}
