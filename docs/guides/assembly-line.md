---
tags:
  - assembly-line
  - modules
  - providers
  - opentofu
---

# Assembly Line

Assembly Line composes onboarded OpenDepot modules and providers into a validated OpenTofu root module, directly in the browser. An administrator must enable it first; see [Assembly Line Configuration](../configuration/assembly-line.md).

Assembly Line is **OpenTofu-only** and **browser-local/export-only**: canvases persist in the browser's `localStorage` (nothing is saved server-side), and the only server-side artifact is the validated ZIP produced at export time.

!!! tip "Related guides"
    - [Guided tour](assembly-line-tutorial.md): a step-by-step walkthrough of the Tofu and Agent basics, with keyboard controls.
    - [Agent assemblies](assembly-line-agents.md): compose Skills, Agents, and MCP servers into a graph and enforce it with a hook.
    - [Schematics](schematics.md): save, share, and import reusable Assembly Line configurations.

![Assembly Line canvas connecting typed variables, a provider, and repeated modules](../img/assembly-line.png#only-dark)
![Assembly Line canvas connecting typed variables, a provider, and repeated modules](../img/assembly-line-light.png#only-light)

## The Assembly Line Workflow

Assembly Line turns a visual canvas into a portable OpenTofu root module:

1. Add a module, provider, or variable from the resource palette.
2. Configure inputs and provider arguments from the node panels.
3. Wire variables and module outputs to downstream inputs.
4. Choose `count` or `for_each` when a module should produce multiple instances.
5. Export the validated `main.tf` and `variables.tf` files.

Select **IaC** in the Assembly Line header to open this canvas. **Agent** switches to [agent assemblies](assembly-line-agents.md).

Wires run from the value's source to the module that reads it, with an arrow at the module end. A wire takes the color of the handle it leaves, so wires from module outputs use the accent and wires from variables use the variable blue. Each wire has a label that names the input it sets:

| Wire | Meaning |
|------|---------|
| Solid | A variable or module output sets a module input. |
| Dashed | A value drives `count` or `for_each`. |
| Grey | A provider configuration is bound to the module. |
| Dashed red | The reference probably has the wrong type. |

**Tidy layout** in the upper left of the canvas arranges the nodes from left to right in dependency order. Variables and providers come first, and each module sits to the right of everything it reads.

## Build a Root Module

Module and provider nodes select an onboarded release. Export emits module releases as pessimistic constraints and provider releases as exact versions. Inputs and provider arguments render only when set on the canvas, so child-module and provider defaults stay in the child configuration.

Variable nodes become declarations in `variables.tf`. A default is emitted only when the canvas defines one. Collection, tuple, object, and optional object types are preserved.

A root variable or module output can connect to a module input or provider argument. References to repeated modules require an explicit all, index, or key selector.

Only versions with an extracted Assembly artifact appear on the canvas. See [Assembly Line Configuration](../configuration/assembly-line.md#provider-and-module-requirements) for administrator requirements.

## Define Complex Variables

Open **Type** on a variable node to pick a primitive, collection, tuple, or object
type. Add nested attributes and optional or default values in the type editor.
The HCL preview updates as you build the type.

![Assembly Line variable editor showing nested map and object types beside the generated HCL preview](../img/assembly-line-variable-current.png#only-dark)
![Assembly Line variable editor showing nested map and object types beside the generated HCL preview](../img/assembly-line-variable-current-light.png#only-light)

This map's values contain a nested `spec` object with `description` and
`timeout` attributes. Each key identifies one `for_each` instance, and each value
holds that instance's configuration.

### Validate Variable Values

Add validations to reject invalid input. Each validation has two parts:

- A condition written as an HCL expression, such as `alltrue([for _, function in var.lambda_functions : length(function.spec.description) <= 100])`.
- An error message that explains how to correct the value.

The HCL preview renders the `validation` block in the exported `variables.tf`.

![Assembly Line validation editor with a syntax-highlighted condition and error message](../img/assembly-line-variable-validations.png#only-dark)
![Assembly Line validation editor with a syntax-highlighted condition and error message](../img/assembly-line-variable-validations-light.png#only-light)

![Expanded HCL preview for var.lambda_functions showing its nested type and validation block](../img/assembly-line-variable-generated-code.png#only-dark)
![Expanded HCL preview for var.lambda_functions showing its nested type and validation block](../img/assembly-line-variable-generated-code-light.png#only-light)

## Configure Module Inputs

Select **Inputs** on a module node to open its typed input form. Each row shows
whether the input is required, its type, and its value controls. The generated
module HCL stays visible beside the form. Use search and pagination for modules
with many inputs.

![Compact Assembly Line module input form with typed fields and a generated HCL preview](../img/assembly-line-module-inputs-current.png#only-dark)
![Compact Assembly Line module input form with typed fields and a generated HCL preview](../img/assembly-line-module-inputs-current-light.png#only-light)

Enter literal values or HCL expressions. When a field contains a supported
OpenTofu function, the editor shows its description and a link to the OpenTofu
documentation.

![Assembly Line HCL expression field showing the replace function hint and OpenTofu documentation link](../img/assembly-line-hcl-expression-functions.png#only-dark)
![Assembly Line HCL expression field showing the replace function hint and OpenTofu documentation link](../img/assembly-line-hcl-expression-functions-light.png#only-light)

Values can come from several places:

- A literal value entered in the form.
- A root variable such as `var.account_id`.
- A module output such as `module.ecr.repo_url`.
- A repeated value such as `each.key` or `each.value.spec.description`.

![The Use input menu lists root variables and module outputs available to a module input](../img/assembly-line-input-value-sources.png#only-dark)
![The Use input menu lists root variables and module outputs available to a module input](../img/assembly-line-input-value-sources-light.png#only-light)

To reference a root variable or module output, choose **Use input** and select a
source. Repeated or collection sources add instance selectors and key or index
controls.

![Module inputs showing a literal value, repeated instance selectors, and selected module outputs](../img/assembly-line-module-inputs-current.png#only-dark)
![Module inputs showing a literal value, repeated instance selectors, and selected module outputs](../img/assembly-line-module-inputs-current-light.png#only-light)

Repeated modules can also use `each.key` and `each.value` in expression fields.
For example, this description input reads a nested value from the current
`for_each` object:

![Module inputs with the description input set to the each.value.spec.description expression](../img/assembly-line-module-inputs-current.png#only-dark)
![Module inputs with the description input set to the each.value.spec.description expression](../img/assembly-line-module-inputs-current-light.png#only-light)

For a variable map or collection reference, choose **One instance** and enter
the index or key expression to select one entry. When the selected entry is an
object, optionally choose a descendant property. For example, selecting
`var.lambda_functions`, **One instance**, `each.key`, and `spec` produces:

```hcl
var.lambda_functions[each.key].spec
```

Leave the descendant selection at **Whole value** to reference the complete
entry. **All instances** clears the descendant selection and passes the full
collection. Type checks use the selected entry or projected property type.

![One instance of var.lambda_functions selected with each.key and the descendant set to Whole value](../img/assembly-line-variable-whole-value.png#only-dark)
![One instance of var.lambda_functions selected with each.key and the descendant set to Whole value](../img/assembly-line-variable-whole-value-light.png#only-light)

![All instances selected for var.lambda_functions with no descendant selector](../img/assembly-line-variable-all-instances.png#only-dark)
![All instances selected for var.lambda_functions with no descendant selector](../img/assembly-line-variable-all-instances-light.png#only-light)

## Repeat Modules with `count` or `for_each`

New module nodes start in **single** mode. To create multiple instances, open
**Repeat this module with `count` or `for_each`** and choose the mode that
matches your input.

![Assembly Line module in single mode with the repeat control](../img/assembly-line-pre-count.png#only-dark)
![Assembly Line module in single mode with the repeat control](../img/assembly-line-pre-count-light.png#only-light)

With `count`, choose **Fixed number** to create the specified number of
instances. Choose **Conditional (create or not)** to create either zero or one
instance from a boolean condition. Fixed-count instances use numeric indexes
such as `module.lambda[0]`; conditional instances use the same indexed form
when they exist.

![Assembly Line count form showing fixed-number and conditional modes](../img/assembly-line-count-form.png#only-dark)
![Assembly Line count form showing fixed-number and conditional modes](../img/assembly-line-count-form-light.png#only-light)

### Use `for_each` for Keyed Instances

Use `for_each` when each instance needs a stable key and its own value. Connect a
map or set variable to the module's repetition input. In the example canvas,
`var.lambda_functions` drives the Lambda, IAM, and ECR modules.

![Assembly Line for_each form showing the selected repetition variable](../img/assembly-line-foreach-form.png#only-dark)
![Assembly Line for_each form showing the selected repetition variable](../img/assembly-line-foreach-form-light.png#only-light)

Each repeated module exposes the standard OpenTofu instance context:

- `each.key` is the map key or set member identifying the current instance.
- `each.value` is the object or value associated with that key.

Use `each.value` to populate instance-specific inputs, for example:

```hcl
description = each.value.spec.description
```

Use `each.key` when the key itself is the useful value, such as a function name:

```hcl
function_name = each.key
```

The UI only offers `each.*` expressions where the surrounding node is repeated,
so the generated configuration remains valid OpenTofu.

## Connect Repeated Outputs

When a repeated module output is a map, Assembly Line asks how to select it.
Choose **All instances** to pass the complete map, or **One instance** and
provide a key expression such as `each.key` to select the matching value.

For example, a repeated IAM module can provide one role ARN per function:

```hcl
iam_role_arn = module.lambda_roles[each.key].role_arns[each.key]
```

The same selector appears when connecting an output from a repeated ECR module:

```hcl
image_uri = module.ecr[each.key].repo_url
```

Each Lambda instance stays paired with its own IAM role and container image.

## Providers

Provider nodes must reference onboarded OpenDepot `Provider` resources with an extracted configuration schema. Configure required and optional attributes and nested blocks from that schema.

A module's provider selector lists only provider nodes whose upstream identity matches the module contract. For example, a module requirement for `hashicorp/aws` can bind to an onboarded OpenDepot Provider whose `providerNamespace/name` is `hashicorp/aws`.

Multiple configurations of one provider share one `required_providers` entry. Give additional configurations an alias, then bind each module-local provider name to the appropriate root configuration.

Select **Configuration** on a provider node to set arguments from the extracted
schema. The form marks optional attributes and shows complex types such as
`set(string)`. Add or remove nested blocks such as `assume_role` inline. Provider
values accept the same typed references as module inputs.

![Assembly Line provider configuration form showing nested blocks, complex attribute types, and its HCL preview](../img/assembly-line-provider-configuration.png#only-dark)
![Assembly Line provider configuration form showing nested blocks, complex attribute types, and its HCL preview](../img/assembly-line-provider-configuration-light.png#only-light)

Provider configuration belongs on the root provider node. Modules then select
the matching provider configuration through their **Providers** panel, keeping
provider setup separate from module input wiring.

### OpenTofu-only eligibility

OpenDepot's provider registry generally mirrors both `registry.opentofu.org` and `registry.terraform.io` origins (see [Consuming Providers](providers.md)). Assembly Line is narrower: it only supports providers whose `spec.providerConfig.upstreamRegistry` resolves to `registry.opentofu.org`.

- The `/assembly` provider palette in the UI filters out any Provider whose upstream registry is not `registry.opentofu.org`, so Terraform-origin providers never appear as candidates.
- Export resolution enforces the same rule authoritatively on the server: a canvas that references a non-OpenTofu Provider fails with a `provider_registry_unsupported` diagnostic, regardless of what the browser submitted.

When Assembly Line is enabled, the Version controller extracts a configuration schema for each provider version, regardless of upstream registry. Providers from both origins remain usable outside Assembly Line.

### Generated provider source

Generated provider source addresses use the provider's **canonical short identity**, never the OpenDepot host:

```text
<providerNamespace>/<providerName>
```

For example, an onboarded Provider with `providerNamespace: hashicorp` and `providerName: aws` renders `source = "hashicorp/aws"` in `required_providers`. OpenDepot is only the *installation location* configured in the generated OpenTofu CLI config, never the provider's identity in HCL.

Generated module source addresses continue to use the OpenDepot module registry host:

```text
<ui.baseUrl host>/<kubernetes namespace>/<Module resource name>/<provider system>
```

Module versions are emitted as pessimistic constraints without a leading `v`. For example, selecting module version `1.1.1` produces:

```hcl
version = "~> 1.1.1"
```

Provider versions remain exact and are emitted without a leading `v`.

## Export

Export sends the canvas to the server, which validates it, resolves the selected
versions, runs OpenTofu initialization, and returns a ZIP of the root module.
Validation failures appear in the export dialog, and no ZIP is returned.

![Assembly Line export complete dialog showing validated OpenTofu initialization](../img/assembly-line-export-complete.png#only-dark)
![Assembly Line export complete dialog showing validated OpenTofu initialization](../img/assembly-line-export-complete-light.png#only-light)

### Downloaded files

A successful download is named `assembly-line.zip` and contains exactly:

```text
main.tf
variables.tf
```

The archive excludes `.terraform`, lock files, state, CLI configuration, command output, and all other temporary files.

## Export Failures

The browser blocks export while nodes are loading or have name, input, provider,
reference, or multiplicity errors. Server diagnostics include a stable error code,
the node, and the field path where available, such as `provider_registry_unsupported`
for a non-OpenTofu provider.

The server returns no ZIP when resource authorization, exact-version resolution,
provider eligibility, rendering, or OpenTofu initialization fails.
