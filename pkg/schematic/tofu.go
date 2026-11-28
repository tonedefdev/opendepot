package schematic

import (
	"github.com/tonedefdev/opendepot/pkg/hclschema"
	"github.com/tonedefdev/opendepot/pkg/hclschema/assemblyexport"
)

// TofuDocument is an OpenTofu assembly. It extends assemblyexport.Request with the sensitivity of each variable and
// the placeholder nodes of a tutorial.
type TofuDocument struct {
	SchemaVersion string                        `json:"schemaVersion"`
	Variables     []TofuVariable                `json:"variables"`
	Modules       []assemblyexport.ModuleNode   `json:"modules"`
	Providers     []assemblyexport.ProviderNode `json:"providers,omitempty"`
	Placeholders  map[string]TofuPlaceholder    `json:"placeholders,omitempty"`
}

// TofuVariable is a canvas variable. A sensitive variable loses its default on export.
type TofuVariable struct {
	assemblyexport.VariableNode
	Sensitive bool `json:"sensitive,omitempty"`
}

// TofuPlaceholder marks a module or provider node in a tutorial as a sample. Contract is the sample contract that
// validation uses for a placeholder module. A placeholder can never be exported to OpenTofu files.
type TofuPlaceholder struct {
	Description string              `json:"description,omitempty"`
	Contract    *hclschema.Contract `json:"contract,omitempty"`
}

// request returns the assemblyexport request for the document.
func (d TofuDocument) request() assemblyexport.Request {
	variables := make([]assemblyexport.VariableNode, 0, len(d.Variables))
	for _, v := range d.Variables {
		variables = append(variables, v.VariableNode)
	}

	return assemblyexport.Request{
		SchemaVersion: d.SchemaVersion,
		Variables:     variables,
		Modules:       d.Modules,
		Providers:     d.Providers,
	}
}

// moduleContracts returns the contracts to check the module nodes against. The sample contract of a placeholder
// takes precedence over the authoritative contract of the same node.
func (d TofuDocument) moduleContracts(authoritative map[string]hclschema.Contract) map[string]hclschema.Contract {
	contracts := make(map[string]hclschema.Contract, len(authoritative)+len(d.Placeholders))
	for id, contract := range authoritative {
		contracts[id] = contract
	}

	for _, id := range d.placeholderIDs() {
		if contract := d.Placeholders[id].Contract; contract != nil {
			contracts[id] = *contract
		}
	}

	return contracts
}

// sanitizeTofu returns the export form of document. Sensitive variables lose their defaults, and sensitive module
// inputs lose their literal values. Module contracts that are missing leave their inputs unchanged.
func sanitizeTofu(document TofuDocument, contracts map[string]hclschema.Contract) TofuDocument {
	sanitized := document
	sanitized.Variables = make([]TofuVariable, 0, len(document.Variables))
	for _, v := range document.Variables {
		if v.Sensitive {
			v.HasDefault = false
			v.Default = assemblyexport.ValueSpec{}
		}

		sanitized.Variables = append(sanitized.Variables, v)
	}

	sanitized.Modules = make([]assemblyexport.ModuleNode, 0, len(document.Modules))
	for _, m := range document.Modules {
		contract, ok := contracts[m.NodeID]
		if ok {
			m.Values = dropSensitiveLiterals(m.Values, contract)
		}

		sanitized.Modules = append(sanitized.Modules, m)
	}

	return sanitized
}

// dropSensitiveLiterals returns values without the inputs that the contract marks sensitive and that carry a literal.
// Inputs that reference other nodes are kept.
func dropSensitiveLiterals(
	values map[string]assemblyexport.InputValue, contract hclschema.Contract,
) map[string]assemblyexport.InputValue {
	if len(values) == 0 {
		return values
	}

	sensitive := map[string]bool{}
	for _, v := range contract.Variables {
		if v.Sensitive {
			sensitive[v.Name] = true
		}
	}

	kept := make(map[string]assemblyexport.InputValue, len(values))
	for name, value := range values {
		if sensitive[name] && containsLiteral(value) {
			continue
		}

		kept[name] = value
	}

	return kept
}

// containsLiteral reports whether value has a literal anywhere in it.
func containsLiteral(value assemblyexport.InputValue) bool {
	if value.Value != nil && value.Value.Mode == "literal" {
		return true
	}

	for _, item := range value.Items {
		if containsLiteral(item) {
			return true
		}
	}

	for _, entry := range value.Entries {
		if containsLiteral(entry.Value) {
			return true
		}
	}

	return false
}

// hasPlaceholders reports whether the document has any placeholder node.
func (d TofuDocument) hasPlaceholders() bool {
	return len(d.Placeholders) > 0
}
