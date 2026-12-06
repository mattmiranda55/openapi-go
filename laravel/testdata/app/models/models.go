package models

import "time"

type Status string

const (
	StatusLead     Status = "lead"
	StatusCustomer Status = "customer"
	StatusArchived Status = "archived"
)

var Statuses = []Status{StatusLead, StatusCustomer, StatusArchived}

type Company struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Domain    *string   `json:"domain"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Contact struct {
	ID        int64      `json:"id"`
	CompanyID *int64     `json:"company_id"`
	Name      string     `json:"name"`
	Email     *string    `json:"email"`
	Status    Status     `json:"status"`
	Slug      string     `json:"slug"`
	BirthDate *time.Time `json:"birth_date"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`

	Company *Company `json:"company,omitzero" model:"belongs_to"`
}

type User struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"-"`
}
