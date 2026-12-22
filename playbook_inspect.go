package main

// Playbook inspection / validation (UX Phase 4 Library).
//
// This is a read-only projection over the existing Playbook definition and
// registry metadata. Validation uses gateway.ValidateParams (the same
// contract the execution path applies) and the PlaybookSave structural rules.
// It never executes tools, runs playbooks, or relaxes gateway policy.

import (
	"fmt"
	"sort"
	"strings"

	"agent1337/internal/gateway"
	"agent1337/internal/registry"
)

// PlaybookInputField pairs a registry param definition with the currently
// configured value in one playbook step.
type PlaybookInputField struct {
	Step         int            `json:"step"`
	Tool         string         `json:"tool"`
	Name         string         `json:"name"`
	Type         string         `json:"type"`
	Required     bool           `json:"required"`
	Default      any            `json:"default,omitempty"`
	Description  string         `json:"description,omitempty"`
	Enum         []string       `json:"enum,omitempty"`
	Min          *int64         `json:"min,omitempty"`
	Max          *int64         `json:"max,omitempty"`
	Schema       map[string]any `json:"schema,omitempty"`
	Value        any            `json:"value"`
	UsesSlot     bool           `json:"usesSlot,omitempty"`
	UsesSlotRefs []int          `json:"usesSlotRefs,omitempty"`
	Missing      bool           `json:"missing,omitempty"`
}

// PlaybookStepInspection describes one step's tool, inputs, availability and
// validation result.
type PlaybookStepInspection struct {
	Step              int                   `json:"step"`
	Tool              string                `json:"tool"`
	Description       string                `json:"description,omitempty"`
	Category          string                `json:"category,omitempty"`
	Kind              string                `json:"kind,omitempty"`
	RiskLevel         string                `json:"riskLevel,omitempty"`
	InputKind         string                `json:"inputKind,omitempty"`
	Offensive         bool                  `json:"offensive,omitempty"`
	RequiresPrivilege bool                  `json:"requiresPrivilege,omitempty"`
	Binaries          []string              `json:"binaries,omitempty"`
	Availability      *ToolAvailabilityInfo `json:"availability,omitempty"`
	Params            map[string]any        `json:"params"`
	CleanParams       map[string]any        `json:"cleanParams,omitempty"`
	Fields            []PlaybookInputField  `json:"fields"`
	ValidationError   string                `json:"validationError,omitempty"`
}

// PlaybookDependency is a prerequisite required by one or more steps.
type PlaybookDependency struct {
	Name         string              `json:"name"`
	Kind         string              `json:"kind"` // binary
	Required     bool                `json:"required"`
	Satisfied    bool                `json:"satisfied"`
	Alternatives []BinaryAlternative `json:"alternatives,omitempty"`
	UsedBySteps  []int               `json:"usedBySteps,omitempty"`
}

// PlaybookInspection is the detailed read-only view used by the Playbook
// Library and pre-run configuration UI.
type PlaybookInspection struct {
	ID                string                   `json:"id,omitempty"`
	Name              string                   `json:"name"`
	Description       string                   `json:"description,omitempty"`
	CreatedAt         int64                    `json:"createdAt,omitempty"`
	Steps             []PlaybookStepInspection `json:"steps"`
	Inputs            []PlaybookInputField     `json:"inputs"`
	Dependencies      []PlaybookDependency     `json:"dependencies"`
	Valid             bool                     `json:"valid"`
	Available         bool                     `json:"available"`
	Ready             bool                     `json:"ready"`
	RequiresPrivilege bool                     `json:"requiresPrivilege"`
	Offensive         bool                     `json:"offensive"`
	Errors            []string                 `json:"errors"`
}

func sortedSlotRefsIn(params map[string]any) []int {
	refs := slotRefsIn(params)
	sort.Ints(refs)
	return refs
}

func inspectPlaybook(pb Playbook, others []Playbook) PlaybookInspection {
	inspection := PlaybookInspection{
		ID:           pb.ID,
		Name:         strings.TrimSpace(pb.Name),
		Description:  pb.Description,
		CreatedAt:    pb.CreatedAt,
		Steps:        make([]PlaybookStepInspection, 0, len(pb.Steps)),
		Inputs:       make([]PlaybookInputField, 0),
		Dependencies: make([]PlaybookDependency, 0),
		Errors:       make([]string, 0),
	}
	addErr := func(format string, args ...any) {
		inspection.Errors = append(inspection.Errors, fmt.Sprintf(format, args...))
	}
	if inspection.Name == "" {
		addErr("nama playbook wajib diisi")
	}
	if len(pb.Steps) == 0 {
		addErr("playbook butuh minimal satu langkah")
	}
	for _, other := range others {
		if strings.EqualFold(other.Name, inspection.Name) && other.ID != pb.ID {
			addErr("playbook %q sudah ada", inspection.Name)
			break
		}
	}

	deps := map[string]*PlaybookDependency{}
	addDependency := func(step int, req BinaryRequirement) {
		d, ok := deps[req.Requirement]
		if !ok {
			d = &PlaybookDependency{
				Name:         req.Requirement,
				Kind:         "binary",
				Required:     true,
				Satisfied:    req.Satisfied,
				Alternatives: append([]BinaryAlternative(nil), req.Alternatives...),
			}
			deps[req.Requirement] = d
		} else {
			d.Satisfied = d.Satisfied && req.Satisfied
		}
		foundStep := false
		for _, existing := range d.UsedBySteps {
			if existing == step {
				foundStep = true
				break
			}
		}
		if !foundStep {
			d.UsedBySteps = append(d.UsedBySteps, step)
		}
	}

	for i, step := range pb.Steps {
		n := i + 1
		params := step.Params
		if params == nil {
			params = map[string]any{}
		}
		si := PlaybookStepInspection{
			Step:   n,
			Tool:   step.Tool,
			Params: params,
			Fields: make([]PlaybookInputField, 0),
		}
		tool, ok := registry.Get(step.Tool)
		if !ok {
			msg := fmt.Sprintf("langkah %d: tool %q tidak dikenal (playbook v1 hanya menerima tool registry)", n, step.Tool)
			si.ValidationError = msg
			addErr("%s", msg)
			inspection.Steps = append(inspection.Steps, si)
			continue
		}
		si.Description = tool.Description
		si.Category = tool.Category
		si.Kind = string(tool.Kind)
		si.RiskLevel = string(tool.RiskLevel)
		si.InputKind = string(tool.InputKind)
		si.Offensive = tool.Offensive
		si.RequiresPrivilege = tool.RequiresPrivilege
		si.Binaries = append([]string(nil), tool.Binaries...)
		avail := evaluateToolAvailability(tool)
		si.Availability = &avail
		inspection.RequiresPrivilege = inspection.RequiresPrivilege || tool.RequiresPrivilege
		inspection.Offensive = inspection.Offensive || tool.Offensive
		for _, req := range avail.Requirements {
			addDependency(n, req)
		}

		// Structural slot check: slots may only reference earlier steps.
		slotOK := true
		for _, ref := range sortedSlotRefsIn(params) {
			if ref >= n {
				slotOK = false
				msg := fmt.Sprintf("langkah %d: slot {{%d}} menunjuk langkah yang belum berjalan", n, ref)
				si.ValidationError = msg
				addErr("%s", msg)
			}
		}

		// Validation uses the same gateway contract as execution. Earlier
		// step references are replaced by shape-valid task slots because no
		// real task IDs exist yet.
		placeholders := make(map[int]string, i)
		for stepNo := 1; stepNo < n; stepNo++ {
			placeholders[stepNo] = fmt.Sprintf("inspect-step-%d", stepNo)
		}
		toValidate := params
		if len(placeholders) > 0 {
			if sub, err := substituteSlots(params, placeholders); err == nil {
				toValidate = sub
			} else if slotOK {
				slotOK = false
				si.ValidationError = err.Error()
				addErr("langkah %d: %s", n, err.Error())
			}
		}
		clean, verr := gateway.ValidateParams(tool, toValidate)
		if verr != nil {
			if si.ValidationError == "" {
				si.ValidationError = verr.Error()
			}
			addErr("langkah %d (%s): %s", n, step.Tool, verr.Error())
		} else {
			si.CleanParams = clean
		}

		for _, p := range tool.Params {
			value, present := params[p.Name]
			rawRefs := []int{}
			if s, isString := value.(string); isString {
				for _, m := range slotRe.FindAllStringSubmatch(s, -1) {
					var ref int
					if _, err := fmt.Sscanf(m[1], "%d", &ref); err == nil {
						rawRefs = append(rawRefs, ref)
					}
				}
				sort.Ints(rawRefs)
			}
			missing := p.Required && (!present || value == nil || (isStringValue(value) && strings.TrimSpace(value.(string)) == ""))
			if p.Default != nil {
				missing = false
			}
			field := PlaybookInputField{
				Step:         n,
				Tool:         step.Tool,
				Name:         p.Name,
				Type:         string(p.Type),
				Required:     p.Required,
				Default:      p.Default,
				Description:  p.Description,
				Enum:         append([]string(nil), p.Enum...),
				Min:          p.Min,
				Max:          p.Max,
				Schema:       p.Schema,
				Value:        value,
				UsesSlot:     len(rawRefs) > 0,
				UsesSlotRefs: rawRefs,
				Missing:      missing,
			}
			si.Fields = append(si.Fields, field)
			inspection.Inputs = append(inspection.Inputs, field)
		}
		inspection.Steps = append(inspection.Steps, si)
	}

	for _, d := range deps {
		sort.Ints(d.UsedBySteps)
		inspection.Dependencies = append(inspection.Dependencies, *d)
	}
	sort.Slice(inspection.Dependencies, func(i, j int) bool {
		return inspection.Dependencies[i].Name < inspection.Dependencies[j].Name
	})

	inspection.Valid = len(inspection.Errors) == 0
	inspection.Available = true
	for _, d := range inspection.Dependencies {
		if d.Required && !d.Satisfied {
			inspection.Available = false
			break
		}
	}
	inspection.Ready = inspection.Valid && inspection.Available
	return inspection
}

func isStringValue(v any) bool {
	_, ok := v.(string)
	return ok
}

// PlaybookInspect returns the detailed, read-only inspection of a saved
// playbook. Unknown IDs are rejected (not silently treated as empty).
func (a *App) PlaybookInspect(id string) (PlaybookInspection, error) {
	list, err := a.loadPlaybooks()
	if err != nil {
		return PlaybookInspection{}, err
	}
	for _, pb := range list {
		if pb.ID == id {
			return inspectPlaybook(pb, list), nil
		}
	}
	return PlaybookInspection{}, fmt.Errorf("playbook %q tidak ditemukan", id)
}

// PlaybookValidate validates candidate Playbook content without saving or
// executing it. Structural rules match PlaybookSave; step parameters are
// checked with gateway.ValidateParams.
func (a *App) PlaybookValidate(pb Playbook) (PlaybookInspection, error) {
	list, err := a.loadPlaybooks()
	if err != nil {
		return PlaybookInspection{}, err
	}
	return inspectPlaybook(pb, list), nil
}
