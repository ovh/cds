# Kubernetes worker security contexts

A CDS administrator can configure security settings for worker pods independently
of the hatchery's own deployment. Pod settings apply to the whole pod. Container
settings apply to both the worker and every service requested by a job, whether
the job uses a service requirement or a workflow service.

Existing installations keep their current behavior until the administrator
configures these settings. Kubernetes continues to enforce the namespace policy
and may reject a pod if the settings are insufficient.
