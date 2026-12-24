package store

import "github.com/bjhara/sandbox-studio/internal/spec"

const flowRules = `# Working agreement

- Use GitHub flow: branch from main, commit in small steps, open a pull request.
- Run the tests before every commit.
- Keep the README up to date with how to build and run the project.`

// Starters are the templates a new user begins with.
func Starters() []Template {
	make := func(name, description, size string, packages ...string) Template {
		s := spec.Default()
		s.Size = size
		s.Repo.ClaudeMD = flowRules
		for _, id := range packages {
			s.Packages = append(s.Packages, spec.Package{ID: id})
		}
		return Template{Name: name, Description: description, Spec: s}
	}
	return []Template{
		make("Blank", "Claude Code, git and Docker, nothing else", "small"),
		make("Python", "Python with uv", "small", "python", "search"),
		make("Web app", "Node.js, pnpm, PostgreSQL and browser tests", "medium", "node", "pnpm", "postgres", "playwright", "search"),
		make("Java service", "Java, Maven, Gradle and PostgreSQL", "medium", "java", "maven", "gradle", "postgres", "search"),
		make("Rust", "Rust with a C compiler", "medium", "rust", "search"),
	}
}
