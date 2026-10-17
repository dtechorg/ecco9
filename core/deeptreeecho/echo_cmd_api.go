package deeptreeecho

import "encoding/json"

// Constructors used by cmd/echo.go. The full identity kernel lives behind
// the orgdte build tag; these keep the server package buildable.

type Identity struct {
	Name string
}

type EmbodiedCognition struct {
	Name string
}

type SelfAssessment struct {
	Identity  *Identity
	Cognition *EmbodiedCognition
}

type Assessment struct {
	Summary string
}

func NewIdentity(name string) *Identity {
	return &Identity{Name: name}
}

func NewEmbodiedCognition(name string) *EmbodiedCognition {
	return &EmbodiedCognition{Name: name}
}

func NewSelfAssessment(identity *Identity, cognition *EmbodiedCognition) *SelfAssessment {
	return &SelfAssessment{Identity: identity, Cognition: cognition}
}

func (sa *SelfAssessment) PerformAssessment() *Assessment {
	name := "Deep Tree Echo"
	if sa != nil && sa.Identity != nil && sa.Identity.Name != "" {
		name = sa.Identity.Name
	}
	return &Assessment{Summary: name + " assessment is available through the identity kernel."}
}

func (sa *SelfAssessment) ExportAssessment(assessment *Assessment) (string, error) {
	if assessment == nil {
		assessment = sa.PerformAssessment()
	}
	b, err := json.Marshal(assessment)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
