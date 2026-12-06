package companies

import (
	"net/http"

	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
)

func Index(r *web.Request) *web.Response {
	companies, err := model.Query[models.Company]().OrderBy("name").Paginate(r, r.Page(15))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(companies)
}

type CompanyForm struct {
	Name   string  `json:"name"`
	Domain *string `json:"domain"`
}

func (f *CompanyForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Min(2), rule.Max(120), rule.Unique("companies", "name")),
		rule.Field(&f.Domain, rule.Regex(`^[a-z0-9.-]+$`)),
	)
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[CompanyForm]()
	if err != nil {
		return web.Fail(err)
	}

	company := models.Company{Name: form.Name, Domain: form.Domain}
	if err := model.Create(r, &company); err != nil {
		return web.Fail(err)
	}

	return web.Created(company)
}

func Show(r *web.Request) *web.Response {
	company, err := model.FromRoute[models.Company](r, "company")
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(company).WithHeader("Cache-Control", "no-store")
}

func Update(r *web.Request) *web.Response {
	company, err := model.FromRoute[models.Company](r, "company")
	if err != nil {
		return web.Fail(err)
	}

	form, err := r.Validate[CompanyForm]()
	if err != nil {
		return web.Fail(err)
	}

	company.Name = form.Name
	company.Domain = form.Domain
	if err := model.Save(r, &company); err != nil {
		return web.Fail(err)
	}

	return web.JSON(company)
}

func Destroy(r *web.Request) *web.Response {
	company, err := model.FromRoute[models.Company](r, "company")
	if err != nil {
		return web.Fail(err)
	}

	if company.Domain != nil {
		return web.Abort(http.StatusConflict)
	}

	return web.NoContent()
}
