## Example

* Workflow Configuration: a pipeline doing an `upload artifact` and another doing a `download artifact`.

![img](../images/artifact-download-workflow.png)

* Run pipeline, check logs

![img](../images/artifact-download-logs.png)

## Download from another run

Set the advanced parameters `workflow` and `number` to select a source workflow and run in the same project. For example, to download a file from run 42 of the Build workflow:

```yaml
- artifactDownload:
    path: ./release
    workflow: Build
    number: "42"
```

Omitting `workflow` selects the current workflow. Omitting `number` or setting it to `"0"` uses the current run number, even if you select another workflow.

## Worker Download Command

You can download an artifact with the built-in action - or use the worker command.

Example of a step script using [worker download command]({{< relref "/docs/components/worker/download.md" >}})

![img](../images/artifact-worker-download.png)
