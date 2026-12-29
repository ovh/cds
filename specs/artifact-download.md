# Download artifacts from a workflow run

A pipeline can reuse artifacts produced by a previous run or by another workflow in the same project. For example, a deployment can select the exact build that was approved for release.

The download step defaults to the current workflow and run. The workflow and run number can be set independently. An empty run number or zero uses the current run number, even when another workflow is selected.

Exporting and importing a pipeline preserves the selected source, including variable expressions. Existing steps that omit both options keep their original behavior.
