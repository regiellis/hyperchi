// Veyra Racing demonstrates HyperChi's content, directives, fragments and form APIs
// through a fictional grand prix recruitment site. Mock writes reset on restart.
package main

import (
	"embed"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"

	"github.com/regiellis/hyperchi/hyperchi"
	"github.com/regiellis/hyperchi/hyperchi/config"
)

//go:embed templates static content
var files embed.FS

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
func run() (err error) {
	cfg := config.FromEnv()
	if os.Getenv("HOST") == "" {
		cfg.Server.Host = "0.0.0.0"
	}
	app, err := newApp(cfg)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, app.Close()) }()
	return app.Serve(cfg.Server.Address())
}
func newApp(cfg *config.Config) (*hyperchi.HyperChi, error) {
	cfg.Database.Disabled = true
	cfg.Assets.HotReload = false
	cfg.Security.CSRF = true
	cfg.Security.CSPPolicy = "default-src 'self'; script-src 'self' 'unsafe-eval'; style-src 'self'; img-src 'self'; font-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'"
	app, err := hyperchi.NewWithConfigE(cfg)
	if err != nil {
		return nil, err
	}
	if err := setup(app); err != nil {
		return nil, errors.Join(err, app.Close())
	}
	return app, nil
}
func setup(app *hyperchi.HyperChi) error {
	// Bound the body before CSRF can parse it. Both JSON and normal HTML forms
	// use the same validation handlers and retain token + origin protection.
	app.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
			}
			next.ServeHTTP(w, r)
		})
	})
	app.Use(http.NewCrossOriginProtection().Handler)
	app.AutoMiddleware()
	static, err := fs.Sub(files, "static")
	if err != nil {
		return err
	}
	if err := app.StaticFS("/static/*", static, hyperchi.StaticOptions{}); err != nil {
		return err
	}
	if err := app.LoadTemplatesFS(files, "templates/*.tmpl"); err != nil {
		return err
	}
	site, err := newSite(app)
	if err != nil {
		return err
	}
	app.SetGlobal("Departments", departments)
	app.SetGlobal("JobCount", len(jobs))
	app.SetGlobal("StoryCount", len(site.articles))
	site.routes(app)
	app.Get("/*", missing)
	return nil
}
func missing(c *hyperchi.Context) error {
	return c.Status(http.StatusNotFound).Page("missing", hyperchi.H{"Title": "This grid box is empty", "Description": "There is no page at this address. It may have moved, or the link may be wrong."})
}
