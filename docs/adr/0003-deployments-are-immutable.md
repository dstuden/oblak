# Deployments are immutable

A Deployment's Source (image, port, env vars, compose file) and Plan can't be edited after creation. To change one, delete it and create a new one. The only actions are start, stop, restart, delete and viewing logs. Updating in place would mean recreating containers, migrating ports and handling partial failures, which is complexity the demo doesn't need. Don't add an "edit" endpoint without revisiting this decision.
