package ashby

import "time"

type ashbyResponse struct {
	Jobs []ashbyJob `json:"jobs"`
}

type ashbyJob struct {
	ID                 string                  `json:"id"`
	Title              string                  `json:"title"`
	Department         string                  `json:"department"`
	Team               string                  `json:"team"`
	EmploymentType     string                  `json:"employmentType"`
	Location           string                  `json:"location"`
	SecondaryLocations []ashbySecondaryLoc     `json:"secondaryLocations"`
	IsRemote           *bool                   `json:"isRemote"`
	IsListed           *bool                   `json:"isListed"`
	WorkplaceType      string                  `json:"workplaceType"`
	PublishedAt        time.Time               `json:"publishedAt"`
	JobURL             string                  `json:"jobUrl"`
	ApplyURL           string                  `json:"applyUrl"`
	DescriptionHTML    string                  `json:"descriptionHtml"`
	DescriptionPlain   string                  `json:"descriptionPlain"`
	Compensation       *ashbyCompensationBlock `json:"compensation"`
}

type ashbySecondaryLoc struct {
	Location string `json:"location"`
}

type ashbyCompensationBlock struct {
	CompensationTierSummary string                   `json:"compensationTierSummary"`
	SummaryComponents       []ashbyCompensationRange `json:"summaryComponents"`
}

type ashbyCompensationRange struct {
	CompensationType string  `json:"compensationType"`
	Interval         string  `json:"interval"`
	CurrencyCode     string  `json:"currencyCode"`
	MinValue         float64 `json:"minValue"`
	MaxValue         float64 `json:"maxValue"`
}
