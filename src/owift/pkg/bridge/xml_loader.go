package bridge

import (
	"bytes"
	"encoding/gob"
	"encoding/xml"
	"fmt"
	"io/ioutil"
	"os"
	"strings"

	"owift/pkg/ast"
	"owift/pkg/token"
)

// MethodSpec describes an Objective-C method parsed from BridgeSupport XML.
type MethodSpec struct {
	Selector    string
	ClassMethod bool
	ReturnType  string
	ArgTypes    []string
}

// ClassSpec describes an Objective-C class and its methods.
type ClassSpec struct {
	Name    string
	Methods map[string]*MethodSpec
}

// FuncSpec describes a C function parsed from BridgeSupport XML.
type FuncSpec struct {
	Name       string
	ReturnType string
	ArgTypes   []string
}

// Dictionary holds Cocoa API metadata parsed from BridgeSupport XML and cached via gob.
type Dictionary struct {
	Classes   map[string]*ClassSpec
	Functions map[string]*FuncSpec
	Constants map[string]string
}

// ValidationError represents a pre-compile Cocoa API error detected using BridgeSupport.
type ValidationError struct {
	Pos     token.Position
	Message string
}

func (e ValidationError) Error() string {
	return fmt.Sprintf("%s: error: %s", e.Pos.String(), e.Message)
}

// NewDictionary creates an empty BridgeSupport Dictionary.
func NewDictionary() *Dictionary {
	return &Dictionary{
		Classes:   make(map[string]*ClassSpec),
		Functions: make(map[string]*FuncSpec),
		Constants: make(map[string]string),
	}
}

// XML schema structures matching Apple .bridgesupport files.
type xmlSignatures struct {
	XMLName   xml.Name      `xml:"signatures"`
	Classes   []xmlClass    `xml:"class"`
	Functions []xmlFunction `xml:"function"`
	Constants []xmlConstant `xml:"constant"`
	Enums     []xmlEnum     `xml:"enum"`
}

type xmlClass struct {
	Name    string      `xml:"name,attr"`
	Methods []xmlMethod `xml:"method"`
}

type xmlMethod struct {
	Selector    string     `xml:"selector,attr"`
	ClassMethod string     `xml:"class_method,attr"`
	Args        []xmlArg   `xml:"arg"`
	Retval      *xmlRetval `xml:"retval"`
}

type xmlFunction struct {
	Name   string     `xml:"name,attr"`
	Args   []xmlArg   `xml:"arg"`
	Retval *xmlRetval `xml:"retval"`
}

type xmlArg struct {
	Type   string `xml:"type,attr"`
	Type64 string `xml:"type64,attr"`
}

type xmlRetval struct {
	Type   string `xml:"type,attr"`
	Type64 string `xml:"type64,attr"`
}

type xmlConstant struct {
	Name   string `xml:"name,attr"`
	Type   string `xml:"type,attr"`
	Type64 string `xml:"type64,attr"`
}

type xmlEnum struct {
	Name  string `xml:"name,attr"`
	Value string `xml:"value,attr"`
}

func pickType(t64, t string) string {
	if t64 != "" {
		return t64
	}
	return t
}

// LoadXMLBytes parses BridgeSupport XML data and merges it into the dictionary.
func (d *Dictionary) LoadXMLBytes(data []byte) error {
	var sig xmlSignatures
	if err := xml.Unmarshal(data, &sig); err != nil {
		return fmt.Errorf("failed to parse BridgeSupport XML: %v", err)
	}

	for _, c := range sig.Classes {
		if c.Name == "" {
			continue
		}
		cs, ok := d.Classes[c.Name]
		if !ok {
			cs = &ClassSpec{
				Name:    c.Name,
				Methods: make(map[string]*MethodSpec),
			}
			d.Classes[c.Name] = cs
		}
		for _, m := range c.Methods {
			if m.Selector == "" {
				continue
			}
			ms := &MethodSpec{
				Selector:    m.Selector,
				ClassMethod: m.ClassMethod == "true",
				ArgTypes:    make([]string, len(m.Args)),
			}
			for i, a := range m.Args {
				ms.ArgTypes[i] = pickType(a.Type64, a.Type)
			}
			if m.Retval != nil {
				ms.ReturnType = pickType(m.Retval.Type64, m.Retval.Type)
			}
			cs.Methods[m.Selector] = ms
		}
	}

	for _, f := range sig.Functions {
		if f.Name == "" {
			continue
		}
		fs := &FuncSpec{
			Name:     f.Name,
			ArgTypes: make([]string, len(f.Args)),
		}
		for i, a := range f.Args {
			fs.ArgTypes[i] = pickType(a.Type64, a.Type)
		}
		if f.Retval != nil {
			fs.ReturnType = pickType(f.Retval.Type64, f.Retval.Type)
		}
		d.Functions[f.Name] = fs
	}

	for _, c := range sig.Constants {
		if c.Name != "" {
			d.Constants[c.Name] = pickType(c.Type64, c.Type)
		}
	}
	for _, e := range sig.Enums {
		if e.Name != "" {
			d.Constants[e.Name] = "q"
		}
	}

	return nil
}

// LoadXMLFile reads and parses a .bridgesupport XML file using Go 1.10-compatible ioutil.ReadFile.
func (d *Dictionary) LoadXMLFile(path string) error {
	data, err := ioutil.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read BridgeSupport file %q: %v", path, err)
	}
	return d.LoadXMLBytes(data)
}

// SaveGob serializes the dictionary to a binary gob cache file (e.g., cocoa_10_9.gob).
func (d *Dictionary) SaveGob(path string) error {
	var buf bytes.Buffer
	enc := gob.NewEncoder(&buf)
	if err := enc.Encode(d); err != nil {
		return fmt.Errorf("failed to encode BridgeSupport gob: %v", err)
	}
	if err := ioutil.WriteFile(path, buf.Bytes(), 0644); err != nil {
		return fmt.Errorf("failed to write BridgeSupport gob %q: %v", path, err)
	}
	return nil
}

// LoadGob loads a previously cached BridgeSupport dictionary from a gob file.
func LoadGob(path string) (*Dictionary, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open BridgeSupport gob %q: %v", path, err)
	}
	defer f.Close()

	var dict Dictionary
	dec := gob.NewDecoder(f)
	if err := dec.Decode(&dict); err != nil {
		return nil, fmt.Errorf("failed to decode BridgeSupport gob %q: %v", path, err)
	}
	if dict.Classes == nil {
		dict.Classes = make(map[string]*ClassSpec)
	}
	if dict.Functions == nil {
		dict.Functions = make(map[string]*FuncSpec)
	}
	if dict.Constants == nil {
		dict.Constants = make(map[string]string)
	}
	return &dict, nil
}

// HasClass returns true if the class exists in the dictionary.
func (d *Dictionary) HasClass(name string) bool {
	_, ok := d.Classes[name]
	return ok
}

// HasMethod returns true if the given Objective-C selector is declared on className.
func (d *Dictionary) HasMethod(className, selector string) bool {
	cs, ok := d.Classes[className]
	if !ok {
		return false
	}
	_, exists := cs.Methods[selector]
	return exists
}

// ValidateProgram performs pre-compile validation of Cocoa method calls against
// classes known to the BridgeSupport dictionary.
func (d *Dictionary) ValidateProgram(prog *ast.Program) []ValidationError {
	if d == nil || len(d.Classes) == 0 {
		return nil
	}
	varTypes := make(map[string]string)
	var errs []ValidationError

	for _, stmt := range prog.Statements {
		switch s := stmt.(type) {
		case *ast.VarDeclStmt:
			if s.TypeName != "" {
				varTypes[s.Name] = s.TypeName
			} else if call, ok := s.Value.(*ast.CallExpr); ok {
				if ident, ok := call.Function.(*ast.IdentExpr); ok && d.HasClass(ident.Name) {
					varTypes[s.Name] = ident.Name
				}
			}
			errs = append(errs, d.validateExpr(s.Value, varTypes)...)

		case *ast.ExprStmt:
			errs = append(errs, d.validateExpr(s.Expr, varTypes)...)
		}
	}
	return errs
}

func (d *Dictionary) validateExpr(expr ast.Expression, varTypes map[string]string) []ValidationError {
	var errs []ValidationError
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return errs
	}

	mem, ok := call.Function.(*ast.MemberExpr)
	if !ok {
		return errs
	}

	ident, ok := mem.Object.(*ast.IdentExpr)
	if !ok {
		return errs
	}

	className, known := varTypes[ident.Name]
	if !known || !d.HasClass(className) {
		return errs
	}

	selector := buildSelector(mem.Property, call.Args)
	if !d.HasMethod(className, selector) {
		errs = append(errs, ValidationError{
			Pos:     call.Pos(),
			Message: fmt.Sprintf("BridgeSupport: class '%s' does not declare selector '%s'", className, selector),
		})
	}
	return errs
}

func buildSelector(methodName string, args []ast.CallArg) string {
	if len(args) == 0 {
		return methodName
	}
	var parts []string
	parts = append(parts, methodName+":")
	for i := 1; i < len(args); i++ {
		if args[i].Label != "" {
			parts = append(parts, args[i].Label+":")
		} else {
			parts = append(parts, ":")
		}
	}
	return strings.Join(parts, "")
}
