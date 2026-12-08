opendepot {
  registry = "registry.example.com"
  targets  = ["copilot"]
}

agent_skill "changelog" {
  source  = "registry.example.com/acme/changelog"
  version = "0.3.2"
  scope   = "project"
}

mcp_server "acme/files" {
  version      = "0.9.0"
  scope        = "project"
  destinations = ["copilot"]
}

mcp_server "acme/github" {
  version      = "1.0.0"
  scope        = "project"
  destinations = ["copilot"]
}

agent "planner" {
  source  = "registry.example.com/acme/release-planner"
  version = "1.2.0"
  scope   = "project"
}

agent_skill "release-notes" {
  source  = "registry.example.com/acme/release-notes"
  version = "1.1.0"
  scope   = "project"
}

agent "reviewer" {
  source  = "registry.example.com/acme/code-reviewer"
  version = "2.0.1"
  scope   = "project"
}

agent "scanner" {
  source  = "registry.example.com/acme/dependency-scanner"
  version = "0.4.0"
  scope   = "project"
}

agent "writer" {
  source  = "registry.example.com/acme/release-writer"
  version = "1.0.0"
  scope   = "project"
}

hook "copilot" {
  assembly = "assembly.json"
}
