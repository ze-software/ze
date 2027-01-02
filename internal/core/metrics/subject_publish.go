// Design: docs/plugin-development/metrics.md — subjects of a plugin that runs in its own process
// Overview: subject.go — the subject and its objects
// Related: subject_sent.go — the daemon side, which takes what is read here

package metrics

import "slices"

// DeclareSubject is MustDeclareSubject with an error for an answer, for a
// plugin that declares its subjects while it starts.
func DeclareSubject(declaration SubjectDeclaration) (*Subject, error) {
	return processSubjects.declare(&declaration)
}

// SubjectsOwnedBy answers the subjects that a plugin declared in this process.
func SubjectsOwnedBy(owner string) []*Subject {
	return processSubjects.ownedBy(owner)
}

// SubjectForm is what a subject is in the scrape, as its declaration says it.
type SubjectForm struct {
	Target    string
	About     string
	Labels    []string
	StateName string // ze_<target>_state
	StateHelp string
	States    []string
	Numbers   []NumberForm
}

// NumberForm is one number of a subject in the scrape.
type NumberForm struct {
	Name    string
	Help    string
	Counter bool     // and not a gauge
	Details []string // the labels that follow those of the object
	// Lines has the options of each line, one for each of Details. The lines of
	// all numbers together have the places of ObjectReading.Numbers.
	Lines [][]string
}

// SubjectReading is a subject as a scrape would show it at one moment.
type SubjectReading struct {
	Complete bool
	Objects  []ObjectReading
}

// ObjectReading is one object of a SubjectReading.
type ObjectReading struct {
	Name  ObjectName
	State State
	// Life is another value for another object that has the same name.
	Life uint64
	// Numbers is empty for an object that does not use the subject.
	Numbers []float64
	// NumbersLife is another value when the numbers began again at 0.
	NumbersLife uint64
}

// Form answers what the subject is in the scrape. Nothing that it reads changes
// after the declaration of a subject of this process.
func (s *Subject) Form() SubjectForm {
	form := SubjectForm{
		Target:    s.target,
		About:     s.about,
		Labels:    slices.Clone(s.labels),
		StateName: scrapeName(s.target, labelState),
		States:    slices.Clone(s.states),
	}
	form.StateHelp = s.names[form.StateName].help
	for i := range s.numbers {
		number := &s.numbers[i]
		name := scrapeName(s.target, number.Type)
		shown := NumberForm{Name: name, Help: s.names[name].help, Counter: number.Kind != NumberGauge}
		for at := range number.Details {
			shown.Details = append(shown.Details, number.Details[at].Label)
		}
		for _, choice := range detailChoices(number.Details) {
			options := make([]string, 0, len(choice))
			for _, label := range choice {
				options = append(options, label.GetValue())
			}
			shown.Lines = append(shown.Lines, options)
		}
		form.Numbers = append(form.Numbers, shown)
	}
	return form
}

// Read copies the subject in one step.
func (s *Subject) Read() SubjectReading {
	s.mu.Lock()
	defer s.mu.Unlock()
	stale := s.stale(s.clock.Now())
	reading := SubjectReading{Complete: s.complete, Objects: make([]ObjectReading, 0, len(s.objects))}
	for _, o := range s.objects {
		shown := ObjectReading{Name: o.name, State: o.state, Life: o.life, NumbersLife: o.numbersLife}
		if stale {
			if o.use() == UseOn {
				shown.State = s.unreadable
			}
		}
		if len(o.cells) > 0 {
			shown.Numbers = make([]float64, len(o.cells))
			for place := range o.cells {
				shown.Numbers[place] = o.cells[place].load()
			}
		}
		reading.Objects = append(reading.Objects, shown)
	}
	return reading
}
