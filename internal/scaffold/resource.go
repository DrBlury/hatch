package scaffold

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Resource is one unit of generation. Its schemas and routes are derived, so
// the recipe does not need five duplicate endpoint entries.
type Resource struct {
	Name       string  `yaml:"name" json:"name"`
	Path       string  `yaml:"path,omitempty" json:"path,omitempty"`
	Properties string  `yaml:"properties,omitempty" json:"properties,omitempty"`
	Fields     []Field `yaml:"fields,omitempty" json:"fields,omitempty"`
	Publish    string  `yaml:"publish,omitempty" json:"publish,omitempty"`
}

func (r Resource) Route() string {
	if r.Path == "" {
		return "/" + strings.ToLower(r.Name) + "s"
	}
	return r.Path
}

func (r Resource) Add(f Files) error {
	if _, ok := f[Manifest]; !ok {
		return fmt.Errorf("a resource needs a service with %s and --with-api", Manifest)
	}
	p, err := DecodeProject(f[Manifest])
	if err != nil {
		return err
	}
	// A fresh render mounts collections before custom endpoints, independent
	// of the order in which the user added them.
	const routes = apiHandlers + "/api.go"
	original := originalSource{routes, f[routes]}
	if err = r.generate(f, p); err != nil {
		return err
	}
	return f.record(func(p *Project) { p.Resources = append(p.Resources, r) }, original)
}

func (r Resource) generate(f Files, p Project) error {
	if !p.WithAPIWeaver {
		return fmt.Errorf("resources require --with-api")
	}
	if err := ValidateIdentifier(r.Name); err != nil {
		return err
	}
	if r.Properties == "" && len(r.Fields) == 0 {
		return fmt.Errorf("provide --properties such as title:string:required,closed:boolean")
	}
	if params, err := pathParams(r.Route()); err != nil || len(params) != 0 {
		return fmt.Errorf("use a static collection path such as /tickets")
	}
	if r.Publish != "" && !topic.MatchString(r.Publish) {
		return fmt.Errorf("invalid publish topic")
	}
	input, err := (Schema{Name: r.Name + "Input", Properties: r.Properties, Fields: r.Fields, Type: "requests"}).generate(f)
	if err != nil {
		return err
	}
	sample, err := json.Marshal(input)
	if err != nil {
		return err
	}
	lower := strings.ToLower(r.Name)
	args := struct {
		Resource
		Project      Project
		Lower        string
		Upper        string
		InputExample string
	}{r, p, lower, strings.ToUpper(r.Name[:1]) + r.Name[1:], string(sample)}
	render := func(src, dest string) error {
		raw, err := templates.ReadFile("templates/resource/" + src + ".tmpl")
		if err != nil {
			return err
		}
		return f.render(dest, raw, args)
	}
	if err := render("record.yml", schemas+"responses/"+r.Name+".yml"); err != nil {
		return err
	}
	if err := render("collection.yml", resources+"custom/"+lower+"_collection.yml"); err != nil {
		return err
	}
	if err := render("item.yml", resources+"custom/"+lower+"_item.yml"); err != nil {
		return err
	}
	if err := Reindex(f); err != nil {
		return err
	}

	// Generate shared helpers only once. Subsequent resources use the local
	// implementation, including any edits the service owner has made to it.
	shared := []string{"store.go", "http.go", "http_test.go"}
	if p.SQL() {
		shared = append(shared, "sql.go")
	} else if p.Mongo() {
		shared = append(shared, "mongo.go")
	}
	_, installed := f["internal/resource/store.go"]
	for _, name := range shared {
		dest := "internal/resource/" + name
		if installed {
			if _, ok := f[dest]; !ok {
				return fmt.Errorf("missing resource support file %s", dest)
			}
			continue
		}
		if err := render(name, dest); err != nil {
			return err
		}
	}
	if err := render("mount.go", apiHandlers+"/"+lower+"_resource.go"); err != nil {
		return err
	}
	return mount(f, func(mux, receiver string) string { return fmt.Sprintf("%s.mount%s(%s)", receiver, args.Upper, mux) })
}
