package greenhouse

import "time"

type greenhouseResponse struct {
	Jobs []greenhouseJob `json:"jobs"`
}

type greenhouseJob struct {
	ID          int64              `json:"id"`
	Title       string             `json:"title"`
	UpdatedAt   time.Time          `json:"updated_at"`
	Location    greenhouseLocation `json:"location"`
	AbsoluteURL string             `json:"absolute_url"`
	Content     string             `json:"content"`

	Departments []greenhouseDepartment `json:"departments"`
	Offices     []greenhouseOffice     `json:"offices"`
}

type greenhouseLocation struct {
	Name string `json:"name"`
}

type greenhouseDepartment struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type greenhouseOffice struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}
