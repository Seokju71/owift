package bridge

import (
	"encoding/xml"
	"io"
	"strings"
)

type xmlSignatures struct {
	XMLName   xml.Name       `xml:"signatures"`
	Classes   []xmlClass     `xml:"class"`
	Protocols []xmlProtocol  `xml:"informal_protocol"`
	Functions []xmlFunction  `xml:"function"`
	Constants []xmlConstant  `xml:"constant"`
	Structs   []xmlStruct    `xml:"struct"`
}

type xmlClass struct {
	Name    string      `xml:"name,attr"`
	Methods []xmlMethod `xml:"method"`
}

type xmlProtocol struct {
	Name    string      `xml:"name,attr"`
	Methods []xmlMethod `xml:"method"`
}

type xmlMethod struct {
	Selector    string      `xml:"selector,attr"`
	ClassMethod string      `xml:"class_method,attr"`
	Optional    string      `xml:"optional,attr"`
	Args        []xmlArg    `xml:"arg"`
	RetVal      *xmlRetVal  `xml:"retval"`
}

type xmlArg struct {
	Index  string `xml:"index,attr"`
	Type   string `xml:"type,attr"`
	Type64 string `xml:"type64,attr"`
}

type xmlRetVal struct {
	Type   string `xml:"type,attr"`
	Type64 string `xml:"type64,attr"`
}

type xmlFunction struct {
	Name   string     `xml:"name,attr"`
	Args   []xmlArg   `xml:"arg"`
	RetVal *xmlRetVal `xml:"retval"`
}

type xmlConstant struct {
	Name   string `xml:"name,attr"`
	Type   string `xml:"type,attr"`
	Type64 string `xml:"type64,attr"`
}

type xmlStruct struct {
	Name   string `xml:"name,attr"`
	Type   string `xml:"type,attr"`
	Type64 string `xml:"type64,attr"`
}

// ParseBridgeSupportXML parses a .bridgesupport XML stream into Registry (XML takes priority).
func ParseBridgeSupportXML(r io.Reader, reg *Registry) error {
	var sig xmlSignatures
	dec := xml.NewDecoder(r)
	if err := dec.Decode(&sig); err != nil {
		return err
	}

	for _, xc := range sig.Classes {
		cls, ok := reg.Classes[xc.Name]
		if !ok {
			cls = &ClassInfo{Name: xc.Name, Methods: make(map[string]*MethodInfo)}
			reg.Classes[xc.Name] = cls
		}
		for _, xm := range xc.Methods {
			m := convertXMLMethod(xm)
			cls.Methods[m.Selector] = m
		}
	}

	for _, xp := range sig.Protocols {
		p, ok := reg.Protocols[xp.Name]
		if !ok {
			p = &ProtocolInfo{Name: xp.Name, Methods: make(map[string]*MethodInfo)}
			reg.Protocols[xp.Name] = p
		}
		for _, xm := range xp.Methods {
			m := convertXMLMethod(xm)
			p.Methods[m.Selector] = m
		}
	}

	for _, xf := range sig.Functions {
		fn := &FuncInfo{Name: xf.Name, ReturnType: "Void"}
		for _, a := range xf.Args {
			enc := pickEncode(a.Type64, a.Type)
			fn.Params = append(fn.Params, ParamInfo{Type: EncodeToOwift(enc)})
		}
		if xf.RetVal != nil {
			fn.ReturnType = EncodeToOwift(pickEncode(xf.RetVal.Type64, xf.RetVal.Type))
		}
		reg.Functions[xf.Name] = fn
	}

	for _, xk := range sig.Constants {
		reg.Constants[xk.Name] = EncodeToOwift(pickEncode(xk.Type64, xk.Type))
	}

	for _, xs := range sig.Structs {
		if _, exists := reg.Structs[xs.Name]; !exists {
			reg.Structs[xs.Name] = &StructInfo{Name: xs.Name, Fields: make(map[string]string)}
		}
	}

	return nil
}

func convertXMLMethod(xm xmlMethod) *MethodInfo {
	m := &MethodInfo{
		Selector:      xm.Selector,
		IsClassMethod: xm.ClassMethod == "true",
		Optional:      xm.Optional == "true",
		ReturnType:    "Void",
		FromXML:       true,
	}
	if xm.RetVal != nil {
		m.ReturnType = EncodeToOwift(pickEncode(xm.RetVal.Type64, xm.RetVal.Type))
	}

	parts := strings.Split(strings.TrimSuffix(xm.Selector, ":"), ":")
	for i, a := range xm.Args {
		enc := pickEncode(a.Type64, a.Type)
		owType := EncodeToOwift(enc)
		label := ""
		if i < len(parts) {
			label = parts[i]
		}
		// Detect trailing NSError** out parameter
		if i == len(xm.Args)-1 && (owType == "NSError**" || strings.HasSuffix(xm.Selector, "error:")) {
			m.ThrowsNSError = true
			continue
		}
		m.Params = append(m.Params, ParamInfo{Label: label, Type: owType})
	}
	return m
}

func pickEncode(type64, type32 string) string {
	if type64 != "" {
		return type64
	}
	return type32
}
