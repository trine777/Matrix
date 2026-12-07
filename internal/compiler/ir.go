package compiler

// Manifest is the output of the Parse stage. Deserialized directly from YAML.
// Only guarantees syntactic correctness, not semantic correctness.
type Manifest struct {
	CompilerVersion      string               `yaml:"compiler_version"`
	Room                 RoomDecl             `yaml:"room"`
	RoomDefinitionPath   string               `yaml:"room_definition_path,omitempty"`
	SkillSource          string               `yaml:"skill_source"`
	QualityProfileSource string               `yaml:"quality_profile_source,omitempty"` // default: {skill_source}/../_quality_profiles
	Workflows            []WorkflowDecl       `yaml:"workflows"`
	Extensions           []NodeDecl           `yaml:"extensions,omitempty"`
	QualityGates         []QualityGateDecl    `yaml:"quality_gates,omitempty"`
	QualityProfiles      []QualityProfileRef  `yaml:"quality_profiles,omitempty"`
	Agents               []AgentDecl          `yaml:"agents"`
	Reviewers            []ReviewerDecl       `yaml:"reviewers,omitempty"`
}

type RoomDecl struct {
	ID             string                 `yaml:"id"`
	RoomKey        string                 `yaml:"room_key"`
	OwnerID        string                 `yaml:"owner_id,omitempty"`
	TaskTypes      []string               `yaml:"task_types"`
	SeatPolicy     map[string]interface{} `yaml:"seat_policy,omitempty"`
	InstancePolicy map[string]interface{} `yaml:"instance_policy,omitempty"`
	// F1 变律 evolution block (optional).
	Evolution *EvolutionDecl `yaml:"evolution,omitempty"`
}

// EvolutionDecl is the room-level pre-route hook configuration (F1 变律).
type EvolutionDecl struct {
	PreRouteEnabled    bool   `yaml:"pre_route_enabled,omitempty"`
	ChooserAgentTier   string `yaml:"chooser_agent_tier,omitempty"`    // rule | gemma | claude | auto
	MetaWorkerURL      string `yaml:"meta_worker_url,omitempty"`
	OnRequestFallback  string `yaml:"on_request_fallback,omitempty"`   // fail | marginal (default marginal)
	HibernateOnRequest bool   `yaml:"hibernate_on_request,omitempty"`  // F2 placeholder; F1 ignores
}

type WorkflowDecl struct {
	ID     string     `yaml:"id"`
	PathID string     `yaml:"path_id"`
	Nodes  []NodeDecl `yaml:"nodes"`
	// F1 变律 workflow_paths binding fields (all optional, emitter fills defaults).
	Priority     *int     `yaml:"priority,omitempty"`      // default 10
	Tags         []string `yaml:"tags,omitempty"`
	Maturity     string   `yaml:"maturity,omitempty"`      // stable | experimental | deprecated; default stable
	Supersedes   string   `yaml:"supersedes,omitempty"`    // path_id this one replaces
	SupersededBy string   `yaml:"superseded_by,omitempty"` // path_id that replaces this
}

type NodeDecl struct {
	ID            string   `yaml:"id"`
	CellID        string   `yaml:"cell_id"`
	SkillFamily   string   `yaml:"skill_family,omitempty"`
	SkillFamilies []string `yaml:"skill_families,omitempty"` // multi-family cell
	Goal          string   `yaml:"goal"`
	OutputFields  []string `yaml:"output_fields"`
	GatePolicy    bool     `yaml:"gate_policy,omitempty"`
	IsFinal       bool     `yaml:"is_final,omitempty"`
}

// Families returns the effective family list for this node.
func (n NodeDecl) Families() []string {
	if len(n.SkillFamilies) > 0 {
		return n.SkillFamilies
	}
	if n.SkillFamily != "" {
		return []string{n.SkillFamily}
	}
	return nil
}

type QualityGateDecl struct {
	GateID     string                 `yaml:"gate_id"`
	Layer      string                 `yaml:"layer"`                // structure | process | quality
	AppliesTo  []string               `yaml:"applies_to"`
	Type       string                 `yaml:"type"`                 // required_fields | output_shape | process_compliance | semantic_quality | delivery_shape
	Checks     []string               `yaml:"checks,omitempty"`
	HardRules  []string               `yaml:"hard_rules,omitempty"`
	Assessment map[string]interface{} `yaml:"assessment,omitempty"` // mode, threshold, dimensions
	Config     map[string]interface{} `yaml:"config,omitempty"`
	// WorldModel is passed through verbatim to the runtime world_model gate
	// (domain / mode / min_health / block_on / max_advisories / fail_closed).
	WorldModel map[string]interface{} `yaml:"world_model,omitempty"`
}

type QualityProfileRef struct {
	Profile   string   `yaml:"profile"`    // profile ID, e.g. "defi_structured_data_v1"
	AppliesTo []string `yaml:"applies_to"` // node IDs
}

type AgentDecl struct {
	AgentID        string `yaml:"agent_id"`
	CredentialHash string `yaml:"credential_hash"`
}

type ReviewerDecl struct {
	ReviewerID string `yaml:"reviewer_id"`
}
