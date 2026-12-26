package lever

type leverJob struct {
	ID               string          `json:"id"`
	Text             string          `json:"text"`
	HostedURL        string          `json:"hostedUrl"`
	ApplyURL         string          `json:"applyUrl"`
	WorkplaceType    string          `json:"workplaceType"`
	Description      string          `json:"description"`
	DescriptionPlain string          `json:"descriptionPlain"`
	CreatedAt        int64           `json:"createdAt"`
	Categories       leverCategories `json:"categories"`
}

type leverCategories struct {
	Commitment string   `json:"commitment"`
	Department string   `json:"department"`
	Location   string   `json:"location"`
	Team       string   `json:"team"`
	AllLocs    []string `json:"allLocations"`
}
