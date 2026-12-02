package downstream

const (
	FormatVersion = 1
	MaxLineBytes  = 1 << 20
	MaxFileBytes  = 64 << 20

	KindHeader  = "header"
	KindVersion = "version"
	KindControl = "control"
	KindEdge    = "edge"

	AccessFree     = "free"
	AccessLicensed = "licensed"

	TitleTermsPending = "pending"

	EdgeWithinVersion = "within_version"
	EdgeCrossVersion  = "cross_version"
	EdgeControlLaw    = "control_law"

	SourceReviewedKnowledge = "reviewed-knowledge"

	ChangeVersionAdded      = "version_added"
	ChangeVersionRemoved    = "version_removed"
	ChangeVersionChanged    = "version_changed"
	ChangeControlAdded      = "control_added"
	ChangeControlRemoved    = "control_removed"
	ChangeControlChanged    = "control_changed"
	ChangeVersionSuperseded = "version_superseded"
	ChangeVersionAmended    = "version_amended"
	ChangeControlSuperseded = "control_superseded"
	ChangeControlAmended    = "control_amended"
	ChangeEdgeAdded         = "edge_added"
	ChangeEdgeRemoved       = "edge_removed"
	ChangeEdgeChanged       = "edge_changed"

	LineageAdded   = "added"
	LineageRemoved = "removed"
)

type VersionKey struct {
	Code    string
	Version string
}

type ControlKey struct {
	Code     string
	Version  string
	Citation string
}

type LawKey struct {
	Country string
	Key     string
	Anchor  string
}

type EdgeTarget struct {
	Control *ControlKey
	Law     *LawKey
}

type IdentityHeader struct {
	Version  int
	Rel      string
	LawBasis map[string]string
}

type VersionRecord struct {
	ID          VersionKey
	Name        string
	Publisher   string
	Language    string
	Released    *string
	Ordinal     int
	Access      string
	LicenceKind string
	LicenceURL  *string
	Supersedes  *VersionKey
	Amends      *VersionKey
}

type ControlTitle struct {
	Value string
	Terms string
}

type ControlText struct {
	TitleOriginal string
	Body          string
	Notes         []string
	Tables        []string
}

type ControlRecord struct {
	ID          ControlKey
	ControlKind string
	Parent      *ControlKey
	Ordinal     int
	Status      string
	Title       ControlTitle
	Supersedes  *ControlKey
	Amends      *ControlKey
	Text        *ControlText
}

type EdgeRecord struct {
	EdgeKind string
	From     ControlKey
	To       EdgeTarget
	Relation string
	Source   string
	Resolved bool
	Evidence *string
}

type Identity struct {
	Header   IdentityHeader
	Versions []VersionRecord
	Controls []ControlRecord
	Edges    []EdgeRecord
}

type PreviousRelease struct {
	Rel            string
	IdentitySHA256 string
}

type ChangesHeader struct {
	Version  int
	Rel      string
	Previous *PreviousRelease
	Baseline bool
}

type AccessChange struct {
	Before string
	After  string
}

type ChangeRecord struct {
	Kind               string
	VersionID          *VersionKey
	ControlID          *ControlKey
	Fields             []string
	Access             *AccessChange
	VersionSuccessor   *VersionKey
	VersionPredecessor *VersionKey
	ControlSuccessor   *ControlKey
	ControlPredecessor *ControlKey
	Change             string
	EdgeKind           string
	From               *ControlKey
	To                 *EdgeTarget
	Relation           string
	Source             string
}

type Changes struct {
	Header  ChangesHeader
	Records []ChangeRecord
}
