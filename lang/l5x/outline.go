package l5x

import "strings"

// The project outline: what Logix Designer's Controller Organizer shows,
// as data. A viewer builds its tree and routine picker from it, then asks
// for one routine at a time. Every routine is listed whatever its
// language, so a viewer can say "not drawn yet" about the ones it cannot
// draw instead of leaving them out.

// Outline is an export's tasks, programs and Add-On Instructions.
type Outline struct {
	Controller string           `json:"controller"`
	Tasks      []OutlineTask    `json:"tasks"`
	Programs   []OutlineProgram `json:"programs"`
	AOIs       []OutlineAOI     `json:"aois"`
	// The rest of the Controller Organizer: controller tags, data types and
	// the I/O configuration. Omitted when the export has none.
	Tags      []OutlineTag      `json:"tags,omitempty"`
	DataTypes []OutlineDataType `json:"dataTypes,omitempty"`
	Modules   []OutlineModule   `json:"modules,omitempty"`
}

// OutlineTag is one tag, as the tag browser lists it. Dims is "10" or
// "2 3"; AliasFor is set on an alias tag, which carries no DataType.
type OutlineTag struct {
	Name        string `json:"name"`
	DataType    string `json:"dataType,omitempty"`
	Dims        string `json:"dims,omitempty"`
	AliasFor    string `json:"aliasFor,omitempty"`
	Description string `json:"description,omitempty"`
	// Comments describe members and bits, keyed by operand (".DN").
	Comments map[string]string `json:"comments,omitempty"`
}

// OutlineDataType is one data type and its visible members (the hidden
// host members behind BOOLs are left out, as Logix Designer hides them).
// User is false for a module- or product-defined type.
type OutlineDataType struct {
	Name        string          `json:"name"`
	User        bool            `json:"user"`
	Description string          `json:"description,omitempty"`
	Members     []OutlineMember `json:"members"`
}

// OutlineMember is one data type member; Dim is 0 for a scalar.
type OutlineMember struct {
	Name     string `json:"name"`
	DataType string `json:"dataType"`
	Dim      int    `json:"dim,omitempty"`
}

// OutlineModule is one I/O module. Parent is the module it hangs off ""
// for the root (the controller's Local module); Address is the slot or IP
// address of its upstream port.
type OutlineModule struct {
	Name      string `json:"name"`
	Catalog   string `json:"catalog,omitempty"`
	Parent    string `json:"parent,omitempty"`
	Address   string `json:"address,omitempty"`
	Inhibited bool   `json:"inhibited,omitempty"`
}

// OutlineTask is one task and the programs it scans, in scan order.
type OutlineTask struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"` // CONTINUOUS | PERIODIC | EVENT
	RateMs   float64  `json:"rateMs,omitempty"`
	Programs []string `json:"programs"`
}

// OutlineProgram is one program and its routines. Main and Disabled are
// omitted when empty / false.
type OutlineProgram struct {
	Name     string           `json:"name"`
	Main     string           `json:"main,omitempty"` // the main routine
	Disabled bool             `json:"disabled,omitempty"`
	Routines []OutlineRoutine `json:"routines"`
	Tags     []OutlineTag     `json:"tags,omitempty"` // program-scoped tags
}

// OutlineRoutine is one routine. Ref selects it for Ladder (with AOIs on,
// for a routine inside an Add-On Instruction) by its scope:
// "Program:<name>/Routine" or "AOI:<name>/Routine", so a program and an
// AOI that share a name never select each other's routines.
type OutlineRoutine struct {
	Name string `json:"name"`
	Type string `json:"type"` // RLL | ST | FBD | SFC
	Ref  string `json:"ref"`
	Line int    `json:"line"`
}

// OutlineAOI is one Add-On Instruction definition, its routines, and the
// tags that are instances of it: the instance context its logic runs in.
type OutlineAOI struct {
	Name      string           `json:"name"`
	Revision  string           `json:"revision,omitempty"`
	Routines  []OutlineRoutine `json:"routines"`
	Instances []AOIInstance    `json:"instances"`
}

// AOIInstance is a tag whose data type is the AOI. Tag is the name as a
// routine in Scope writes it; Scope is "" for a controller tag, else
// "Program:<name>" (Logix notation, as ld.Rung.Scope). Dims is set for an
// array of instances ("4"), whose elements are each an instance.
type AOIInstance struct {
	Tag   string `json:"tag"`
	Scope string `json:"scope,omitempty"`
	Dims  string `json:"dims,omitempty"`
}

// ProjectOutline lists an export's tasks, programs, routines and AOIs.
//
// Instances are found by data type among controller and program tags. An
// instance nested inside a UDT member or another AOI's local tags is not
// listed: it has no tag of its own to pick.
func ProjectOutline(f *File) Outline {
	o := Outline{Tasks: []OutlineTask{}, Programs: []OutlineProgram{}, AOIs: []OutlineAOI{}}
	if f == nil || f.Controller == nil {
		return o
	}
	c := f.Controller
	o.Controller = c.Name
	for _, t := range c.Tasks {
		progs := append([]string{}, t.Programs...)
		o.Tasks = append(o.Tasks, OutlineTask{Name: t.Name, Type: t.Type, RateMs: t.RateMs, Programs: progs})
	}
	for _, p := range c.Programs {
		o.Programs = append(o.Programs, OutlineProgram{
			Name: p.Name, Main: p.MainRoutineName, Disabled: p.Disabled,
			Routines: outlineRoutines("Program:"+p.Name, p.Routines),
			Tags:     outlineTags(p.Tags),
		})
	}
	o.Tags = outlineTags(c.Tags)
	for _, d := range c.DataTypes {
		od := OutlineDataType{Name: d.Name, User: d.User(), Description: d.Description, Members: []OutlineMember{}}
		for _, m := range d.Members {
			if !m.Hidden {
				od.Members = append(od.Members, OutlineMember{Name: m.Name, DataType: m.DataType, Dim: m.Dimension})
			}
		}
		o.DataTypes = append(o.DataTypes, od)
	}
	for _, m := range c.Modules {
		om := OutlineModule{Name: m.Name, Catalog: m.CatalogNumber, Inhibited: m.Inhibited}
		if m.ParentModule != m.Name {
			om.Parent = m.ParentModule
		}
		for _, port := range m.Ports {
			if port.Upstream {
				om.Address = port.Address
			}
		}
		o.Modules = append(o.Modules, om)
	}
	for _, a := range c.AOIs {
		oa := OutlineAOI{
			Name: a.Name, Revision: a.Revision,
			Routines:  outlineRoutines("AOI:"+a.Name, a.Routines),
			Instances: []AOIInstance{},
		}
		for _, t := range c.Tags {
			if isInstance(t, a.Name) {
				oa.Instances = append(oa.Instances, AOIInstance{Tag: t.Name, Dims: t.Dimensions})
			}
		}
		for _, p := range c.Programs {
			for _, t := range p.Tags {
				if isInstance(t, a.Name) {
					oa.Instances = append(oa.Instances, AOIInstance{Tag: t.Name, Scope: "Program:" + p.Name, Dims: t.Dimensions})
				}
			}
		}
		o.AOIs = append(o.AOIs, oa)
	}
	return o
}

func outlineTags(ts []*Tag) []OutlineTag {
	var out []OutlineTag
	for _, t := range ts {
		out = append(out, OutlineTag{Name: t.Name, DataType: t.DataType, Dims: t.Dimensions, AliasFor: t.AliasFor, Description: t.Description, Comments: t.Comments})
	}
	return out
}

func outlineRoutines(scope string, rs []*Routine) []OutlineRoutine {
	out := []OutlineRoutine{}
	for _, r := range rs {
		out = append(out, OutlineRoutine{Name: r.Name, Type: r.Type, Ref: scope + "/" + r.Name, Line: r.Line})
	}
	return out
}

// isInstance: Logix names are case-insensitive. An alias tag carries no
// DataType of its own in an export, so it never matches.
func isInstance(t *Tag, aoi string) bool {
	return strings.EqualFold(t.DataType, aoi)
}
