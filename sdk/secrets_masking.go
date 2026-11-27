package sdk

// The WithoutSecrets methods return a copy whose secrets are replaced by PasswordPlaceholder, for
// what leaves the API without being needed by anyone, such as events. They never modify what they
// are called on: slices and maps are copied, not masked in place.

func maskedValue(variableType, value string) string {
	if NeedPlaceholder(variableType) {
		return PasswordPlaceholder
	}
	return value
}

func maskedSecret(value string) string {
	if value == "" {
		return ""
	}
	return PasswordPlaceholder
}

func (v ProjectVariable) WithoutSecrets() ProjectVariable {
	v.Value = maskedValue(v.Type, v.Value)
	return v
}

func (v ApplicationVariable) WithoutSecrets() ApplicationVariable {
	v.Value = maskedValue(v.Type, v.Value)
	return v
}

func (v EnvironmentVariable) WithoutSecrets() EnvironmentVariable {
	v.Value = maskedValue(v.Type, v.Value)
	return v
}

func (k ProjectKey) WithoutSecrets() ProjectKey {
	k.Private = maskedSecret(k.Private)
	return k
}

func (k ApplicationKey) WithoutSecrets() ApplicationKey {
	k.Private = maskedSecret(k.Private)
	return k
}

func (k EnvironmentKey) WithoutSecrets() EnvironmentKey {
	k.Private = maskedSecret(k.Private)
	return k
}

func (s RepositoryStrategy) WithoutSecrets() RepositoryStrategy {
	s.Password = maskedSecret(s.Password)
	s.SSHKeyContent = maskedSecret(s.SSHKeyContent)
	return s
}

func (config IntegrationConfig) WithoutSecrets() IntegrationConfig {
	if config == nil {
		return nil
	}
	masked := config.Clone()
	masked.Blur()
	return masked
}

func (config IntegrationConfigMap) WithoutSecrets() IntegrationConfigMap {
	if config == nil {
		return nil
	}
	masked := make(IntegrationConfigMap, len(config))
	for k, c := range config {
		masked[k] = c.WithoutSecrets()
	}
	return masked
}

func (p IntegrationModel) WithoutSecrets() IntegrationModel {
	p.DefaultConfig = p.DefaultConfig.WithoutSecrets()
	p.AdditionalDefaultConfig = p.AdditionalDefaultConfig.WithoutSecrets()
	p.PublicConfigurations = p.PublicConfigurations.WithoutSecrets()
	return p
}

func (pf ProjectIntegration) WithoutSecrets() ProjectIntegration {
	pf.Config = pf.Config.WithoutSecrets()
	pf.Model = pf.Model.WithoutSecrets()
	return pf
}

func (a Application) WithoutSecrets() Application {
	a.Variables = mapSlice(a.Variables, ApplicationVariable.WithoutSecrets)
	a.Keys = mapSlice(a.Keys, ApplicationKey.WithoutSecrets)
	a.RepositoryStrategy = a.RepositoryStrategy.WithoutSecrets()
	if a.DeploymentStrategies != nil {
		strategies := make(map[string]IntegrationConfig, len(a.DeploymentStrategies))
		for k, c := range a.DeploymentStrategies {
			strategies[k] = c.WithoutSecrets()
		}
		a.DeploymentStrategies = strategies
	}
	return a
}

func (e Environment) WithoutSecrets() Environment {
	e.Variables = mapSlice(e.Variables, EnvironmentVariable.WithoutSecrets)
	e.Keys = mapSlice(e.Keys, EnvironmentKey.WithoutSecrets)
	return e
}

func (p Project) WithoutSecrets() Project {
	p.Variables = mapSlice(p.Variables, ProjectVariable.WithoutSecrets)
	p.Keys = mapSlice(p.Keys, ProjectKey.WithoutSecrets)
	p.Integrations = mapSlice(p.Integrations, ProjectIntegration.WithoutSecrets)
	p.Applications = mapSlice(p.Applications, Application.WithoutSecrets)
	p.Environments = mapSlice(p.Environments, Environment.WithoutSecrets)
	p.Workflows = mapSlice(p.Workflows, Workflow.WithoutSecrets)
	p.VCSServers = mapSlice(p.VCSServers, VCSProject.WithoutSecrets)
	return p
}

func (v VCSProject) WithoutSecrets() VCSProject {
	v.Auth.Token = maskedSecret(v.Auth.Token)
	return v
}

func (n ProjectNotification) WithoutSecrets() ProjectNotification {
	n.Auth.Headers = mapValues(n.Auth.Headers, maskedSecret)
	return n
}

func (i ProjectVariableSetItem) WithoutSecrets() ProjectVariableSetItem {
	if i.Type == ProjectVariableTypeSecret {
		i.Value = maskedSecret(i.Value)
	}
	return i
}

func (vs ProjectVariableSet) WithoutSecrets() ProjectVariableSet {
	vs.Items = mapSlice(vs.Items, ProjectVariableSetItem.WithoutSecrets)
	return vs
}

func (w Workflow) WithoutSecrets() Workflow {
	w.Applications = mapValues(w.Applications, Application.WithoutSecrets)
	w.Environments = mapValues(w.Environments, Environment.WithoutSecrets)
	w.ProjectIntegrations = mapValues(w.ProjectIntegrations, ProjectIntegration.WithoutSecrets)
	w.Integrations = mapSlice(w.Integrations, func(i WorkflowProjectIntegration) WorkflowProjectIntegration {
		i.ProjectIntegration = i.ProjectIntegration.WithoutSecrets()
		i.Config = i.Config.WithoutSecrets()
		return i
	})
	return w
}

func (o Operation) WithoutSecrets() Operation {
	o.RepositoryStrategy = o.RepositoryStrategy.WithoutSecrets()
	return o
}

func mapSlice[T any](s []T, f func(T) T) []T {
	if s == nil {
		return nil
	}
	masked := make([]T, len(s))
	for i := range s {
		masked[i] = f(s[i])
	}
	return masked
}

func mapValues[K comparable, T any](m map[K]T, f func(T) T) map[K]T {
	if m == nil {
		return nil
	}
	masked := make(map[K]T, len(m))
	for k, v := range m {
		masked[k] = f(v)
	}
	return masked
}
