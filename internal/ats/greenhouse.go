package ats

type Location struct {
}

type greenhouseJob struct {
	ID          int64    `json:"id"`
	Title       string   `json:"title"`
	CompanyName string   `json:"company_name"`
	Location    Location `json:"location"`
}

type greenhouseResponse struct {
}
