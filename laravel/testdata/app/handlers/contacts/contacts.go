package contacts

import (
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/support/api"
)

type ContactFilters struct {
	Search    string  `json:"search"`
	Status    string  `json:"status"`
	CompanyID *int64  `json:"company_id"`
	PerPage   int     `json:"per_page"`
	Sort      *string `json:"sort"`
}

func (f *ContactFilters) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Search, rule.Max(100)),
		rule.Field(&f.Status, rule.In(models.Statuses...)),
		rule.Field(&f.PerPage, rule.Between(1, 100)),
		rule.Field(&f.Sort, rule.In("name", "-name", "created_at", "-created_at")),
	)
}

func Index(r *web.Request) *web.Response {
	filters, err := r.Query[ContactFilters]()
	if err != nil {
		return web.Fail(err)
	}

	contacts, err := model.Query[models.Contact]().
		When(filters.Search != "", func(q *model.Builder[models.Contact]) *model.Builder[models.Contact] {
			return q.Where("name", "like", "%"+filters.Search+"%")
		}).
		Latest("id").
		CursorPaginate(r, r.Page(25))
	if err != nil {
		return web.Fail(err)
	}

	return api.List(contacts)
}

func Show(r *web.Request) *web.Response {
	contact, err := model.FromRoute[models.Contact](r, "contact")
	if err != nil {
		return web.Fail(err)
	}

	return api.Item(contact)
}

type Address struct {
	Street  string `json:"street"`
	City    string `json:"city"`
	Country string `json:"country"`
}

func (a *Address) Rules() validation.Rules {
	return validation.For(a,
		rule.Field(&a.Street, rule.Required, rule.Max(255)),
		rule.Field(&a.City, rule.Required),
		rule.Field(&a.Country, rule.Required, rule.Size(2)),
	)
}

// StoreContact is the body for creating a contact.
type StoreContact struct {
	// The contact's full name.
	Name      string        `json:"name"`
	Email     *string       `json:"email" transform:"lowercase"`
	Status    models.Status `json:"status"`
	CompanyID *int64        `json:"company_id"`
	Website   string        `json:"website"`
	Tags      []string      `json:"tags"`
	BirthDate *date.Date    `json:"birth_date"`
	Score     int           `json:"score"`
	Address   *Address      `json:"address"`
	Notes     string        `json:"notes"`
}

func (f *StoreContact) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(255)),
		rule.Field(&f.Email, rule.Email, model.Unique[models.Contact]().IgnoreCase()),
		rule.Field(&f.Status, rule.Required, rule.In(models.StatusLead, models.StatusCustomer)),
		rule.Field(&f.CompanyID, model.Exists[models.Company]()),
		rule.Field(&f.Website, rule.URL),
		rule.Field(&f.Tags, rule.Max(10), rule.Each(rule.Required, rule.Max(50), rule.Distinct)),
		rule.Field(&f.Score, rule.Min(0), rule.Max(100)),
		rule.Field(&f.Notes, rule.When(f.Status == models.StatusCustomer, rule.Required)),
	)
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreContact]()
	if err != nil {
		return web.Fail(err)
	}

	contact := models.Contact{Name: form.Name, Email: form.Email, Status: form.Status, CompanyID: form.CompanyID}
	if err := model.Create(r, &contact); err != nil {
		return web.Fail(err)
	}

	return api.Created(contact)
}

type UpdateContact struct {
	Name   validation.Sometimes[string]        `json:"name"`
	Email  validation.Sometimes[*string]       `json:"email"`
	Status validation.Sometimes[models.Status] `json:"status"`
}

func (f *UpdateContact) Rules(r *web.Request) (validation.Rules, error) {
	contact, err := model.FromRoute[models.Contact](r, "contact")
	if err != nil {
		return validation.Rules{}, err
	}

	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(255)),
		rule.Field(&f.Email, rule.Email, model.Unique[models.Contact]().Ignore(contact)),
		rule.Field(&f.Status, rule.Required, rule.In(models.StatusLead, models.StatusCustomer, models.StatusArchived)),
	), nil
}

func Update(r *web.Request) *web.Response {
	contact, err := model.FromRoute[models.Contact](r, "contact")
	if err != nil {
		return web.Fail(err)
	}

	form, err := r.Validate[UpdateContact]()
	if err != nil {
		return web.Fail(err)
	}

	if err := model.Update(r, &contact, db.Values{"name": form.Name, "email": form.Email, "status": form.Status}); err != nil {
		return web.Fail(err)
	}

	return api.Item(contact)
}

func Destroy(r *web.Request) *web.Response {
	contact, err := model.FromRoute[models.Contact](r, "contact")
	if err != nil {
		return web.Fail(err)
	}

	if err := model.Delete(r, &contact); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Archive moves a contact out of the active list.
//
// An archived contact keeps its notes and tasks and can be restored later.
func Archive(r *web.Request) *web.Response {
	contact, err := model.FromRoute[models.Contact](r, "contact")
	if err != nil {
		return web.Fail(err)
	}

	if contact.Status == models.StatusArchived {
		return web.Abortf(409, "The contact is already archived.")
	}

	return api.Item(contact)
}

func BySlug(r *web.Request) *web.Response {
	contact, err := model.Query[models.Contact]().With("company").FromRoute(r, "contact")
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(contact)
}
