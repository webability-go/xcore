package xcore

import (
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	//	"sync"
)

/*
class to compile and keep a Template string
A template is a set of HTML/XML (or any other language) set of:

Comments:
   %-- comments --%
Fields:
  {{field}}
  {{field>Subfield>Subfield}}
  {{field|html}}    -- HTML-escape the value before injection
  {{field|js}}      -- JavaScript string-escape the value
  {{field|url}}     -- URL-query-encode the value
  {{field|raw}}     -- no escaping (default when no filter is given)
Language injection
  ##entry##
Subtemplates:
   xml/html code
   [[id]]
     xml/html code
     [[id]]
     xml/html code indented
     [[]]
     xml/html code
   [[]]
Meta elements:
   ??xx??   if/then/else
   @@xx@@   loops
   &&xx&&   references
   !!xx!!   debug (dump)

Thread safety note (fix 3.10):
  An XTemplate is safe for concurrent Execute / ExecuteSafe calls once it has been
  fully compiled (NewXTemplateFromString, NewXTemplateFromFile, or LoadString/LoadFile).
  Methods that mutate the template (AddTemplate, LoadFile, LoadString) must NOT be
  called concurrently with Execute or with each other. The recommended pattern is
  "compile once, execute many": build the template at start-up in a single goroutine,
  then share the read-only compiled value freely across goroutines.

Output escaping note (fix 3.1):
  By default {{field}} injects values without any escaping. When a template produces
  HTML and field values can come from untrusted sources, always use an output filter:
    {{name|html}}   -- safe for HTML text content / attributes
    {{cb|js}}       -- safe inside a JS string literal
    {{q|url}}       -- safe as a URL query parameter value
*/

// MetaString and other consts:
//
//	type of elements present in the template
const (
	MetaString  = 0 // a simple string to integrate into the code
	MetaComment = 1 // Comment, ignore it

	MetaLanguage  = 2 // one param of the URL parameters list, index-1 based
	MetaReference = 3 // reference to a sub-template
	MetaRange     = 4 // loop over a collection
	MetaCondition = 5 // conditional injection
	MetaDump      = 6 // debug dump
	MetaVariable  = 7 // simple variable injection

	MetaTemplateStart = 101 // Temporal nested box start tag
	MetaTemplateEnd   = 102 // Temporal nested box end tag

	MetaUnused = -1 // a "not used anymore" param to be freed
)

// maxTemplateDepth is the maximum allowed sub-template nesting depth.
// Recursive or mutually-referencing templates are aborted at this depth (fix 3.2 / 3.5).
const maxTemplateDepth = 64

// maxTemplateFileSize is the upper bound for template files loaded from disk.
// Files larger than this limit are rejected to prevent memory exhaustion (fix 3.6).
const maxTemplateFileSize = 10 * 1024 * 1024 // 10 MB

// XTemplateParam is a parameter definition into the template
type XTemplateParam struct {
	ParamType int
	Data      string
}

// Clone will make a copy of the param
func (tp *XTemplateParam) Clone() *XTemplateParam {
	return &XTemplateParam{ParamType: tp.ParamType, Data: tp.Data}
}

// XTemplateData is an Array of all the parameters into the template
type XTemplateData []XTemplateParam

// XTemplate is the plain template structure.
// See the package-level comment for thread-safety and output-escaping rules.
type XTemplate struct {
	Name         string
	Root         *XTemplateData
	SubTemplates map[string]*XTemplate
	Father       *XTemplate
	// mutex        sync.RWMutex
}

// NewXTemplate will create a new empty template
func NewXTemplate() *XTemplate {
	return &XTemplate{}
}

// NewXTemplateFromFile will create a new template from a file containing the template code
func NewXTemplateFromFile(file string) (*XTemplate, error) {
	t := &XTemplate{}
	err := t.LoadFile(file)
	if err != nil {
		return nil, err
	}
	return t, nil
}

// NewXTemplateFromString will create a new template from a string containing the template code
func NewXTemplateFromString(data string) (*XTemplate, error) {
	t := &XTemplate{}
	err := t.LoadString(data)
	if err != nil {
		return nil, err
	}
	return t, nil
}

// LoadFile will load a file into the template.
//
// WARNING (fix 3.7): the file path is passed directly to os.Open without sanitisation.
// If the path originates from user input, validate and restrict it to a known safe
// directory before calling this function to prevent path-traversal attacks.
func (t *XTemplate) LoadFile(file string) error {
	// 3.6: validate file size before reading to guard against DoS
	info, err := os.Stat(file)
	if err != nil {
		return err
	}
	if info.Size() > maxTemplateFileSize {
		return fmt.Errorf("xcore.XTemplate.LoadFile: file %q size %d exceeds limit %d", file, info.Size(), maxTemplateFileSize)
	}
	tFile, err := os.Open(file)
	if err != nil {
		return err
	}
	// 3.8: defer Close so the descriptor is always released even if ReadAll fails
	defer tFile.Close()
	// 3.8: io.ReadAll replaces deprecated ioutil.ReadAll
	data, err := io.ReadAll(tFile)
	if err != nil {
		return err
	}
	return t.LoadString(string(data))
}

// LoadString will load a string into the template
func (t *XTemplate) LoadString(data string) error {
	return t.compile(data)
}

// templateCodex is the metalanguage parser of the templates.
// It is compiled only once for the whole package (a compiled regexp is safe for
// concurrent use), not on every LoadString/LoadFile.
var templateCodex = regexp.MustCompile(
	`(?s)` +
		`(%)--(.*?)--%(\n|\r|\r\n|\n\r)?` +
		`|(#)#([a-zA-Z0-9-_\.]+?)##` +
		`|(&)&([a-zA-Z0-9-_\=\>\:\|\.]+?)&&` +
		`|(@)@([a-zA-Z0-9-_\=\>\:\|\.]+?)@@` +
		`|(\?)\?([a-zA-Z0-9-_\=\>\:\|\.]+?)\?\?` +
		`|(\!)\!([a-zA-Z0-9-_\=\>\:\|\.]+?)\!\!` +
		`|(\{)\{([a-zA-Z0-9-_\=\>\:\|\.]+?)\}\}` +
		`|\[\[(\])\](\n|\r|\r\n|\n\r)?` +
		`|(\[)\[([a-z0-9\|\.\-_]+?)\]\](\n|\r|\r\n|\n\r)?`)

// compile will interprete the template code into objects
func (t *XTemplate) compile(data string) error {
	// One single pass gives both the positions and the submatches
	// (index pairs: [0:2] full match, [2n:2n+2] group n; -1 = group not matched).
	locs := templateCodex.FindAllStringSubmatchIndex(data, -1)
	indexes := make([][]int, len(locs))
	matches := make([][]string, len(locs))
	for i, loc := range locs {
		indexes[i] = loc[0:2]
		m := make([]string, len(loc)/2)
		for g := range m {
			if loc[2*g] >= 0 {
				m[g] = data[loc[2*g]:loc[2*g+1]]
			}
		}
		matches[i] = m
	}

	var compiled XTemplateData
	pointer := 0
	for i, x := range indexes {
		if pointer != x[0] {
			compiled = append(compiled, XTemplateParam{ParamType: MetaString, Data: data[pointer:x[0]]})
		}
		param := XTemplateParam{}
		if matches[i][1] == "%" {
			param.ParamType = MetaComment
			param.Data = matches[i][2]
		} else if matches[i][4] == "#" {
			param.ParamType = MetaLanguage
			param.Data = matches[i][5]
		} else if matches[i][6] == "&" {
			param.ParamType = MetaReference
			param.Data = matches[i][7]
		} else if matches[i][8] == "@" {
			param.ParamType = MetaRange
			param.Data = matches[i][9]
		} else if matches[i][10] == "?" {
			param.ParamType = MetaCondition
			param.Data = matches[i][11]
		} else if matches[i][12] == "!" {
			param.ParamType = MetaDump
			param.Data = matches[i][13]
		} else if matches[i][14] == "{" {
			param.ParamType = MetaVariable
			param.Data = matches[i][15]
			// An unknown output filter is not a compile error (existing templates
			// must keep loading), but it is never silent: the value will be
			// injected raw, so it is reported once, at load time.
			if _, filter := splitFilter(param.Data); !isKnownOutputFilter(filter) {
				log.Printf("xcore.XTemplate: unknown output filter %q in {{%s}}, value will be injected raw (known filters: html, js, url, urlquery, raw)", filter, param.Data)
			}
		} else if matches[i][18] == "[" {
			param.ParamType = MetaTemplateStart
			param.Data = matches[i][19]
		} else if matches[i][16] == "]" {
			param.ParamType = MetaTemplateEnd
		} else {
			param.ParamType = MetaUnused
		}
		compiled = append(compiled, param)
		pointer = x[1]
	}
	if pointer != len(data) {
		compiled = append(compiled, XTemplateParam{ParamType: MetaString, Data: data[pointer:]})
	}

	// second pass: build sub-template hierarchy
	startpointers := []int{}
	subtemplates := []*XTemplate{}
	actualtemplate := t
	for i, x := range compiled {
		if x.ParamType == MetaTemplateStart {
			startpointers = append(startpointers, i)
			subtemplates = append(subtemplates, actualtemplate)
			actualtemplate = &XTemplate{Name: x.Data}
		} else if x.ParamType == MetaTemplateEnd {
			last := len(startpointers) - 1
			if last < 0 {
				return errors.New("Error: template mismatch Start/End")
			}
			startpointer := startpointers[last]
			startpointers = startpointers[:last]

			var subset XTemplateData
			for ptr := startpointer + 1; ptr < i; ptr++ {
				if compiled[ptr].ParamType != MetaUnused {
					subset = append(subset, compiled[ptr])
					compiled[ptr].ParamType = MetaUnused
				}
			}
			actualtemplate.Root = &subset

			uppertemplate := subtemplates[last]
			subtemplates = subtemplates[:last]

			pospipe := strings.Index(actualtemplate.Name, "|")
			if pospipe >= 0 {
				vals := strings.Split(actualtemplate.Name, "|")
				for _, v := range vals {
					if len(v) > 0 {
						uppertemplate.AddTemplate(v, actualtemplate)
					}
				}
			} else {
				uppertemplate.AddTemplate(actualtemplate.Name, actualtemplate)
			}
			actualtemplate = uppertemplate
			compiled[startpointer].ParamType = MetaUnused
			compiled[i].ParamType = MetaUnused
		}
	}
	if len(startpointers) > 0 {
		return errors.New("Error: template mismatch Start/End")
	}

	// last pass: compact array
	currentpointer := 0
	for i, x := range compiled {
		if x.ParamType != MetaUnused {
			if currentpointer != i {
				compiled[currentpointer] = x
			}
			currentpointer++
		}
	}
	compiled = compiled[:currentpointer]
	t.Root = &compiled
	return nil
}

// AddTemplate will add a sub template to this template
func (t *XTemplate) AddTemplate(name string, tmpl *XTemplate) {
	if t.SubTemplates == nil {
		t.SubTemplates = make(map[string]*XTemplate)
	}
	tmpl.Father = t
	t.SubTemplates[name] = tmpl
}

// GetTemplate gets a sub template by name, searching up the Father chain.
// Protected against cyclic Father pointers by a depth limit (fix 3.5).
func (t *XTemplate) GetTemplate(name string) *XTemplate {
	return t.getTemplateSafe(name, 0)
}

// getTemplateSafe is the cycle-safe implementation of GetTemplate (fix 3.5).
func (t *XTemplate) getTemplateSafe(name string, depth int) *XTemplate {
	if depth > maxTemplateDepth {
		return nil
	}
	if t.SubTemplates != nil {
		if tmp := t.SubTemplates[name]; tmp != nil {
			return tmp
		}
	}
	if t.Father != nil {
		return t.Father.getTemplateSafe(name, depth+1)
	}
	return nil
}

// Execute will inject the Data into the template and return the final string.
// If the template Root has not been compiled, Execute returns an empty string.
// Use ExecuteSafe to distinguish a genuine empty output from a compilation error (fix 3.9).
// Any error reported by ExecuteSafe is written to the standard log (never discarded);
// the (possibly partial) output is still returned.
func (t *XTemplate) Execute(data XDatasetDef) string {
	result, err := t.ExecuteSafe(data)
	if err != nil {
		log.Printf("xcore.XTemplate.Execute: %v", err)
	}
	return result
}

// ExecuteSafe will inject the Data into the template and return the final string
// together with any error. An error is returned when the template Root has not
// been compiled (fix 3.9), or when the sub-template nesting goes deeper than
// maxTemplateDepth (recursive or mutually-referencing templates). In the latter case
// the output built so far is also returned (the too-deep part is left empty).
func (t *XTemplate) ExecuteSafe(data XDatasetDef) (string, error) {
	if t.Root == nil {
		return "", errors.New("xcore.XTemplate.ExecuteSafe: template Root has not been compiled")
	}
	var err error
	if data != nil {
		var language *XLanguage
		lang, _ := data.Get("#")
		if lang != nil {
			language, _ = lang.(*XLanguage)
		}
		stack := &XDatasetCollection{}
		stack.Push(data)
		result := t.injectorDepth(stack, language, 0, &err)
		return result, err
	}
	result := t.injectorDepth(nil, nil, 0, &err)
	return result, err
}

// injectorDepth is the main injection engine with depth tracking (fix 3.2).
// errp receives the first error found during the injection (the injection goes on
// with the rest of the template so the output stays as complete as possible).
func (t *XTemplate) injectorDepth(datacol XDatasetCollectionDef, language *XLanguage, depth int, errp *error) string {
	if t.Root == nil {
		return ""
	}
	if depth > maxTemplateDepth {
		if *errp == nil {
			where := ""
			if t.Name != "" {
				where = fmt.Sprintf(" at template %q", t.Name)
			}
			*errp = fmt.Errorf("xcore.XTemplate: sub-template nesting deeper than %d levels (recursive template?)%s", maxTemplateDepth, where)
		}
		return ""
	}
	var injected []string
	for _, v := range *t.Root {
		switch v.ParamType {
		case MetaString:
			injected = append(injected, v.Data)

		case MetaComment:
			// ignored

		case MetaLanguage:
			if language != nil {
				injected = append(injected, language.Get(v.Data))
			}

		case MetaReference:
			xid := strings.Split(v.Data, ":")
			if len(xid) == 3 {
				field := xid[1]
				prefix := xid[2]
				// datacol is nil when Execute(nil) is called: there is no data,
				// so the field value is empty and only the prefix template applies.
				value := ""
				if datacol != nil {
					value, _ = datacol.GetDataString(field)
				}
				subt := t.GetTemplate(prefix + value)
				if subt != nil {
					injected = append(injected, subt.injectorDepth(datacol, language, depth+1, errp))
				} else {
					subt = t.GetTemplate(prefix)
					if subt != nil {
						injected = append(injected, subt.injectorDepth(datacol, language, depth+1, errp))
					}
				}
			} else {
				template := ""
				if len(xid) >= 1 {
					template = xid[0]
				}
				subt := t.GetTemplate(template)
				if subt != nil {
					withds := false
					// datacol is nil when Execute(nil) is called: no dataset to push.
					if len(xid) == 2 && datacol != nil {
						dcl, _ := datacol.GetData(xid[1])
						ds, ok := dcl.(XDatasetDef)
						if ok {
							withds = true
							datacol.Push(ds)
						}
					}
					injected = append(injected, subt.injectorDepth(datacol, language, depth+1, errp))
					if withds {
						datacol.Pop()
					}
				}
			}

		case MetaVariable: // {{path|filter}}
			if datacol != nil {
				// 3.1: optional output filter prevents XSS
				fieldPath, filter := splitFilter(v.Data)
				d, _ := datacol.GetDataString(fieldPath)
				injected = append(injected, applyOutputFilter(d, filter))
			}

		case MetaRange:
			xdata := strings.Split(v.Data, ":")
			subdataid := xdata[0]
			subtemplateid := xdata[0]
			if len(xdata) > 1 {
				subtemplateid = xdata[1]
			}
			subt := t.GetTemplate(subtemplateid)
			if subt != nil && datacol != nil {
				cl, _ := datacol.GetCollection(subdataid)
				if cl != nil && cl.Count() > 0 {
					for i := 0; i < cl.Count(); i++ {
						tmp := t.GetTemplate(subtemplateid + ".key." + strconv.Itoa(i))
						if tmp == nil && i == 0 {
							tmp = t.GetTemplate(subtemplateid + ".first")
						}
						if tmp == nil && i == cl.Count()-1 {
							tmp = t.GetTemplate(subtemplateid + ".last")
						}
						if tmp == nil && i%2 == 0 {
							tmp = t.GetTemplate(subtemplateid + ".even")
						}
						if tmp == nil {
							tmp = subt
						}
						// 3.4: guard against nil entry from Get
						dcl, ok := cl.Get(i)
						if !ok || dcl == nil {
							continue
						}
						// .counter goes into its own small overlay layer pushed on top
						// of the element, instead of being written into the element
						// itself: the caller's data is never mutated, so the same data
						// (shared, cached) can be executed concurrently without a
						// "concurrent map writes" fatal error. GetData searches the
						// stack from the top, so {{.counter}} resolves to the overlay
						// and every other field falls through to the element.
						datacol.Push(dcl)
						datacol.Push(&XDataset{".counter": i + 1})
						injected = append(injected, tmp.injectorDepth(datacol, language, depth+1, errp))
						datacol.Pop()
						datacol.Pop()
					}
				} else {
					tmp := t.GetTemplate(subtemplateid + ".none")
					if tmp == nil {
						tmp = subt
					}
					injected = append(injected, tmp.injectorDepth(datacol, language, depth+1, errp))
				}
			}

		case MetaCondition:
			xdata := strings.Split(v.Data, ":")
			subdataid := xdata[0]
			subtemplateid := xdata[0]
			if len(xdata) > 1 {
				subtemplateid = xdata[1]
			}
			subt := t.GetTemplate(subtemplateid)
			var value interface{}
			if datacol != nil {
				value, _ = datacol.GetData(subdataid)
			}
			if subt != nil && value != nil {
				withds := false
				svalue := ""
				ds, ok := value.(XDatasetDef)
				if b, isbool := value.(bool); isbool && !b {
					// A boolean false is a false condition: render [id.false] if
					// the author defined it, else [id.none], else nothing. It never
					// falls back to the true-case template [id] (before v2.5.0 it did,
					// because "false" was handled like any other non-empty value).
					tmp := t.GetTemplate(subtemplateid + ".false")
					if tmp == nil {
						tmp = t.GetTemplate(subtemplateid + ".none")
					}
					if tmp != nil {
						injected = append(injected, tmp.injectorDepth(datacol, language, depth+1, errp))
					}
				} else if ok {
					withds = true
					datacol.Push(ds)
					svalue = "array"
				} else {
					svalue = fmt.Sprint(value)
				}
				if svalue != "" {
					tmp := t.GetTemplate(subtemplateid + "." + svalue)
					if tmp != nil {
						subt = tmp
					}
					injected = append(injected, subt.injectorDepth(datacol, language, depth+1, errp))
				}
				if withds {
					datacol.Pop()
				}
			}
			// value absent or empty: render subtemplateid+".none" if the
			// template author defined one; otherwise render nothing.
			//
			// Bug fixed 2026-08-22: this used to fall back to "subt" (the
			// TRUE-case template) whenever no ".none" was found, i.e.
			// "if tmp == nil { tmp = subt }". That made ??field:template??
			// render the true-case content UNCONDITIONALLY for any caller
			// that didn't bother defining a ".none" — the condition was
			// silently inert. Every ??/@@ author on top of this library
			// learned to always define an explicit (even empty) ".none" as
			// a defensive workaround; the one place that forgot rendered a
			// "structure locked" banner on an unlocked structure (Synoikia,
			// consola/edificios/administrar). Correct behavior: absent
			// ".none" means empty output, exactly like {{field}} on a
			// missing field and like @@collection@@ with no ".none" on an
			// empty collection (see TestMetaLoopEmptyNoNone).
			if value == nil || fmt.Sprint(value) == "" {
				if tmp := t.GetTemplate(subtemplateid + ".none"); tmp != nil {
					injected = append(injected, tmp.injectorDepth(datacol, language, depth+1, errp))
				}
			}

		case MetaDump:
			if datacol != nil && (v.Data == "dump" || v.Data == "list") {
				dsubstr, _ := datacol.Get(0)
				if dsubstr != nil {
					injected = append(injected, dsubstr.GoString())
				}
			}

		default:
			injected = append(injected, "THE METALANGUAGE FROM OUTERSPACE IS NOT SUPPORTED: "+fmt.Sprint(v.ParamType))
		}
	}
	return strings.Join(injected, "")
}

// String will transform the XTemplate into a readable string for humans
func (t *XTemplate) String() string {
	if t.Root == nil {
		return "xcore.XTemplate{}"
	}
	sdata := []string{}
	for _, val := range *t.Root {
		sdata = append(sdata, fmt.Sprintf("%v", val))
	}
	sort.Strings(sdata)
	return "xcore.XTemplate{" + strings.Join(sdata, " ") + "}"
}

// GoString will transform the XTemplate into a readable string for humans with value indexes
func (t *XTemplate) GoString() string {
	if t.Root == nil {
		return "#xcore.XTemplate{}"
	}
	sdata := []string{}
	for _, val := range *t.Root {
		sdata = append(sdata, fmt.Sprintf("%#v", val))
	}
	sort.Strings(sdata)
	return "#xcore.XTemplate{" + strings.Join(sdata, " ") + "}"
}

// Clone will make a full new copy of the template into a new memory space.
// Mutations to the clone do not affect the original and vice versa.
func (t *XTemplate) Clone() *XTemplate {
	cloned := &XTemplate{Name: t.Name}
	if t.Root != nil {
		var newroot XTemplateData
		for _, td := range *t.Root {
			newroot = append(newroot, *td.Clone())
		}
		cloned.Root = &newroot
	}
	if t.SubTemplates != nil {
		newsubtemplates := map[string]*XTemplate{}
		for id, xt := range t.SubTemplates {
			// 3.3: set Father on the CLONED sub, not on the original xt
			clonedSub := xt.Clone()
			clonedSub.Father = cloned
			newsubtemplates[id] = clonedSub
		}
		cloned.SubTemplates = newsubtemplates
	}
	cloned.Father = t.Father
	return cloned
}

// ---------------------------------------------------------------------------
// Output filter helpers (fix 3.1)
// ---------------------------------------------------------------------------

// splitFilter separates a field path from an optional output-filter suffix.
//
//	"name"      -> ("name", "")
//	"name|html" -> ("name", "html")
//	"a>b|url"   -> ("a>b", "url")
func splitFilter(data string) (fieldPath, filter string) {
	if idx := strings.LastIndex(data, "|"); idx >= 0 {
		return data[:idx], data[idx+1:]
	}
	return data, ""
}

// applyOutputFilter applies the named output filter to value.
// Supported filters: "html", "js", "url" / "urlquery", "raw" / "" (no-op).
func applyOutputFilter(value, filter string) string {
	// keep in sync with isKnownOutputFilter
	switch filter {
	case "html":
		return html.EscapeString(value)
	case "js":
		return escapeJS(value)
	case "url", "urlquery":
		return url.QueryEscape(value)
	default:
		return value
	}
}

// isKnownOutputFilter reports whether filter is one of the filters handled by
// applyOutputFilter ("" means no filter). Any other filter injects the value raw.
func isKnownOutputFilter(filter string) bool {
	switch filter {
	case "", "raw", "html", "js", "url", "urlquery":
		return true
	}
	return false
}

// escapeJS escapes s for safe embedding inside a JavaScript string literal.
// It neutralises HTML meta-characters (<, >, &) to prevent injection when
// the JS literal is inside an HTML document, and escapes U+2028 / U+2029
// which some JS engines treat as line terminators.
func escapeJS(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 8)
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\'':
			b.WriteString(`\'`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '<':
			b.WriteString(`\x3C`)
		case '>':
			b.WriteString(`\x3E`)
		case '&':
			b.WriteString(`\x26`)
		case '\u2028': // Unicode line separator: emitted as the 6-char escape \u2028
			b.WriteString(`\u2028`)
		case '\u2029': // Unicode paragraph separator: emitted as the 6-char escape \u2029
			b.WriteString(`\u2029`)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
