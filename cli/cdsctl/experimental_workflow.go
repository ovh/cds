package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/rockbears/yaml"
	"github.com/spf13/cobra"

	"github.com/ovh/cds/cli"
	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/cdsclient"
)

var experimentalWorkflowCmd = cli.Command{
	Name:  "workflow",
	Short: "CDS Experimental workflow commands",
}

func experimentalWorkflow() *cobra.Command {
	return cli.NewCommand(experimentalWorkflowCmd, nil, []*cobra.Command{
		cli.NewGetCommand(workflowRunCmd, workflowRunFunc, nil, withAllCommandModifiers()...),
		cli.NewDeleteCommand(workflowV2RunDeleteCmd, workflowV2RunDeleteFunc, nil, withAllCommandModifiers()...),
		cli.NewCommand(workflowRestartCmd, workflowRestartFunc, nil, withAllCommandModifiers()...),
		cli.NewListCommand(workflowRunHistoryCmd, workflowRunHistoryFunc, nil, withAllCommandModifiers()...),
		cli.NewCommand(workflowRunGetCmd, workflowRunGetFunc, nil, withAllCommandModifiers()...),
		cli.NewListCommand(workflowRunInfosListCmd, workflowRunInfosListFunc, nil, withAllCommandModifiers()...),
		cli.NewGetCommand(workflowRunStatusCmd, workflowRunStatusFunc, nil, withAllCommandModifiers()...),
		cli.NewCommand(workflowRunStopCmd, workflowRunStopFunc, nil, withAllCommandModifiers()...),
		cli.NewCommand(workflowLintCmd, workflowLintFunc, nil, withAllCommandModifiers()...),
		cli.NewListCommand(workflowRunSearchCmd, workflowRunSearchFunc, nil, withAllCommandModifiers()...),
		experimentalWorkflowRunLogs(),
		experimentalWorkflowJob(),
		experimentalWorkflowResult(),
		experimentalWorkflowVersion(),
		experimentalWorkflowRunNumber(),
	})
}

var workflowLintCmd = cli.Command{
	Name:    "lint",
	Short:   "Lint workflow files",
	Example: "cdsctl experimental workflow lint .cds/workflows",
	Ctx:     []cli.Arg{},
	Args: []cli.Arg{
		{Name: "cds_workflow_directory"},
	},
}

func workflowLintFunc(v cli.Values) error {
	files, err := os.ReadDir(v.GetString("cds_workflow_directory"))
	if err != nil {
		return err
	}

	hasErrors := false
	for _, f := range files {
		bts, err := os.ReadFile(fmt.Sprintf("%s/%s", strings.TrimSuffix(v.GetString("cds_workflow_directory"), "/"), f.Name()))
		if err != nil {
			return err
		}
		var wf sdk.V2Workflow
		if err := yaml.Unmarshal(bts, &wf); err != nil {
			fmt.Printf("File %s: unable to unmarshal yaml: %v\n", f.Name(), err)
			hasErrors = true
			continue
		}
		resp, err := client.EntityLint(context.Background(), sdk.EntityTypeWorkflow, wf)
		if err != nil {
			fmt.Printf("File %s: unable to check file: %v\n", f.Name(), err)
			hasErrors = true
			continue
		}
		if len(resp.Messages) == 0 {
			fmt.Printf("File %s: workflow OK\n", f.Name())
			continue
		}
		fmt.Printf("File %s: %d errors found\n", f.Name(), len(resp.Messages))
		for _, e := range resp.Messages {
			fmt.Printf("    %s\n", e)
		}
		hasErrors = true
	}
	if hasErrors {
		cli.OSExit(1)
	}
	return nil
}

var workflowRunInfosListCmd = cli.Command{
	Name:    "info",
	Aliases: []string{"i", "infos"},
	Short:   "Retrieve the list of workflow run information",
	Example: "cdsctl experimental workflow info <proj_key> <workflow_run_id>",
	Ctx:     []cli.Arg{},
	Args: []cli.Arg{
		{Name: "proj_key"},
		{Name: "workflow_run_id"},
	},
	Mcp: true,
}

func workflowRunInfosListFunc(v cli.Values) (cli.ListResult, error) {
	projKey := v.GetString("proj_key")
	workflowRunID := v.GetString("workflow_run_id")
	runInfos, err := client.WorkflowV2RunInfoList(context.Background(), projKey, workflowRunID)
	if err != nil {
		return nil, err
	}
	return cli.AsListResult(runInfos), nil
}

var workflowRunSearchCmd = cli.Command{
	Name:    "search",
	Aliases: []string{""},
	Short:   "Search a workflow run inside a project",
	Example: "cdsctl experimental workflow search",
	Ctx:     []cli.Arg{},
	Args:    []cli.Arg{},
	Flags: []cli.Flag{
		{Name: "commit"},
		{Name: "workflow", Usage: "<vcs>/<repo>/<workflow_name>"},
		{Name: "repository", Usage: "<vcs>/<repo>"},
		{Name: "project"},
		{Name: "branch"},
		{Name: "status"},
		{Name: "actor"},
		{Name: "query", Usage: "free text search, all given words must match"},
		{Name: "offset"},
		{Name: "limit"},
	},
}

type CliRun struct {
	ID           string                  `json:"id" cli:"id"`
	ProjectKey   string                  `json:"project_key" cli:"project_key"`
	VCSServer    string                  `json:"vcs_server" cli:"vcs_server"`
	Repository   string                  `json:"repository" cli:"repository"`
	WorkflowName string                  `json:"workflow_name" cli:"workflow_name"`
	User         string                  `json:"user" cli:"user"`
	Status       sdk.V2WorkflowRunStatus `json:"status" cli:"status"`
	RunNumber    int64                   `json:"run_number" cli:"run_number"`
	Started      time.Time               `json:"started" cli:"started"`
	LastModified time.Time               `json:"last_modified" cli:"last_modified"`
	RefName      string                  `json:"ref_name" cli:"ref_name"`
	Commit       string                  `json:"commit" cli:"commit"`
	Author       string                  `json:"author" cli:"author"`
}

func cliRunsFromV2(runs []sdk.V2WorkflowRun) []CliRun {
	cliRuns := make([]CliRun, len(runs))
	for i, r := range runs {
		cliRuns[i] = CliRun{
			ID:           r.ID,
			ProjectKey:   r.ProjectKey,
			VCSServer:    r.VCSServer,
			Repository:   r.Repository,
			WorkflowName: r.WorkflowName,
			User:         r.Initiator.Username(),
			Status:       r.Status,
			RunNumber:    r.RunNumber,
			Started:      r.Started,
			LastModified: r.LastModified,
			RefName:      r.Contexts.Git.RefName,
			Commit:       r.Contexts.Git.Sha,
			Author:       r.Contexts.Git.Author,
		}
	}
	return cliRuns
}

func workflowRunSearchFunc(v cli.Values) (cli.ListResult, error) {
	commit := v.GetString("commit")
	workflow := v.GetString("workflow")
	repository := v.GetString("repository")
	projKey := v.GetString("project")
	branch := v.GetString("branch")
	status := v.GetString("status")
	actor := v.GetString("actor")
	query := v.GetString("query")

	offset, err := v.GetInt64("offset")
	if err != nil {
		return nil, err
	}
	limit, err := v.GetInt64("limit")
	if err != nil {
		return nil, err
	}
	if offset < 0 {
		offset = 0
	}
	if limit == 0 {
		limit = 1
	}
	if limit > 100 {
		limit = 100
	}

	mods := make([]cdsclient.RequestModifier, 0)
	if commit != "" {
		mods = append(mods, cdsclient.WithQueryParameter("commit", commit))
	}
	if workflow != "" {
		mods = append(mods, cdsclient.Workflows(workflow))
	}
	if branch != "" {
		mods = append(mods, cdsclient.WithQueryParameter("branch", branch))
	}
	if actor != "" {
		mods = append(mods, cdsclient.WithQueryParameter("actor", actor))
	}
	if status != "" {
		mods = append(mods, cdsclient.WithQueryParameter("status", status))
	}
	if repository != "" {
		mods = append(mods, cdsclient.WithQueryParameter("repository", repository))
	}
	if query != "" {
		mods = append(mods, cdsclient.WithQueryParameter("query", query))
	}

	var runs []sdk.V2WorkflowRun
	if projKey == "" {
		// Search accross all project
		runs, err = client.WorkflowV2RunSearchAllProjects(context.Background(), offset, limit, mods...)
	} else {
		mods = append(mods, cdsclient.WithQueryParameter("offset", fmt.Sprintf("%d", offset)))
		mods = append(mods, cdsclient.WithQueryParameter("limit", fmt.Sprintf("%d", limit)))
		runs, err = client.WorkflowV2RunSearch(context.Background(), projKey, mods...)
	}

	if err != nil {
		return nil, err
	}

	return cli.AsListResult(cliRunsFromV2(runs)), nil
}

var workflowRunHistoryCmd = cli.Command{
	Name:    "history",
	Aliases: []string{"h"},
	Short:   "Display the run history for the given workflow",
	Example: "cdsctl experimental workflow history <proj_key> <vcs_identifier> <repo_identifier> <workflow_name>",
	Ctx:     []cli.Arg{},
	Args: []cli.Arg{
		{Name: "proj_key"},
		{Name: "vcs_identifier"},
		{Name: "repo_identifier"},
		{Name: "workflow_name"},
	},
	Flags: []cli.Flag{
		{
			Name: "commit",
		},
		{
			Name: "offset",
		},
		{
			Name: "limit",
		},
	},
	Mcp: true,
}

func workflowRunHistoryFunc(v cli.Values) (cli.ListResult, error) {
	projKey := v.GetString("proj_key")
	vcsId := v.GetString("vcs_identifier")
	repoId := v.GetString("repo_identifier")
	wkfName := v.GetString("workflow_name")
	commit := v.GetString("commit")

	offset, err := v.GetInt64("offset")
	if err != nil {
		return nil, err
	}
	limit, err := v.GetInt64("limit")
	if err != nil {
		return nil, err
	}
	if offset < 0 {
		offset = 0
	}
	if limit < 0 {
		limit = 0
	}
	if limit > 100 {
		limit = 100
	}

	vcsName := ""
	// If vcsId looks like a UUID, resolve it to the VCS name.
	if sdk.IsValidUUID(vcsId) {
		vcsList, err := client.ProjectVCSList(context.Background(), projKey)
		if err != nil {
			return nil, err
		}
		for _, vcs := range vcsList {
			if vcs.ID == vcsId {
				vcsName = vcs.Name
				break
			}
		}
		if vcsName == "" {
			return nil, fmt.Errorf("VCS with ID %q not found in project %s", vcsId, projKey)
		}
	} else {
		vcsName = vcsId
	}

	repoName := ""
	// If repoId looks like a UUID, resolve it to the repository name.
	if sdk.IsValidUUID(repoId) {
		repos, err := client.ProjectVCSRepositoryList(context.Background(), projKey, vcsName)
		if err != nil {
			return nil, err
		}
		for _, r := range repos {
			if r.ID == repoId {
				repoName = r.Name
				break
			}
		}
		if repoName == "" {
			return nil, fmt.Errorf("repository with ID %q not found in VCS %s/%s", repoId, projKey, vcsName)
		}
	} else {
		repoName = repoId
	}

	wkfIdentifier := vcsName + "/" + repoName + "/" + wkfName

	mods := make([]cdsclient.RequestModifier, 0)
	mods = append(mods, cdsclient.Workflows(wkfIdentifier))

	if commit != "" {
		mods = append(mods, cdsclient.WithQueryParameter("commit", commit))
	}
	if offset > 0 {
		mods = append(mods, cdsclient.WithQueryParameter("offset", fmt.Sprintf("%d", offset)))
	}
	if limit > 0 {
		mods = append(mods, cdsclient.WithQueryParameter("limit", fmt.Sprintf("%d", limit)))
	}

	runs, err := client.WorkflowV2RunSearch(context.Background(), projKey, mods...)
	if err != nil {
		return nil, err
	}

	type CliRun struct {
		ID           string                  `json:"id" cli:"id"`
		ProjectKey   string                  `json:"project_key" cli:"project_key"`
		VCSServer    string                  `json:"vcs_server" cli:"vcs_server"`
		Repository   string                  `json:"repository" cli:"repository"`
		WorkflowName string                  `json:"workflow_name" cli:"workflow_name"`
		User         string                  `json:"user" cli:"user"`
		Status       sdk.V2WorkflowRunStatus `json:"status" cli:"status"`
		RunNumber    int64                   `json:"run_number" cli:"run_number"`
		Started      time.Time               `json:"started" cli:"started"`
		LastModified time.Time               `json:"last_modified" cli:"last_modified"`
		RefName      string                  `json:"ref_name" cli:"ref_name"`
		Commit       string                  `json:"commit" cli:"commit"`
	}
	runsHistory := make([]CliRun, len(runs))
	for i, r := range runs {
		runsHistory[i] = CliRun{
			ID:           r.ID,
			ProjectKey:   r.ProjectKey,
			VCSServer:    r.VCSServer,
			Repository:   r.Repository,
			WorkflowName: r.WorkflowName,
			User:         r.Initiator.Username(),
			Status:       r.Status,
			RunNumber:    r.RunNumber,
			Started:      r.Started,
			LastModified: r.LastModified,
			RefName:      r.Contexts.Git.RefName,
			Commit:       r.Contexts.Git.Sha,
		}
	}
	return cli.AsListResult(runsHistory), nil
}

var workflowRunGetCmd = cli.Command{
	Name:    "get",
	Aliases: []string{"show"},
	Short:   "Retrieve a workflow run with its workflow definition and jobs (JSON)",
	Example: "cdsctl experimental workflow get <proj_key> <workflow_run_id>",
	Ctx:     []cli.Arg{},
	Args: []cli.Arg{
		{Name: "proj_key"},
		{Name: "workflow_run_id"},
	},
}

func workflowRunGetFunc(v cli.Values) error {
	projKey := v.GetString("proj_key")
	runID := v.GetString("workflow_run_id")
	run, err := client.WorkflowV2RunStatus(context.Background(), projKey, runID)
	if err != nil {
		return err
	}
	jobs, err := client.WorkflowV2RunJobs(context.Background(), projKey, runID)
	if err != nil {
		return err
	}
	results, err := client.WorkflowV2RunResultList(context.Background(), projKey, runID)
	if err != nil {
		return err
	}
	payload := struct {
		Run     *sdk.V2WorkflowRun        `json:"run"`
		Jobs    []sdk.V2WorkflowRunJob    `json:"jobs"`
		Results []sdk.V2WorkflowRunResult `json:"results"`
	}{Run: run, Jobs: jobs, Results: results}
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	fmt.Println(string(b))
	return nil
}

var workflowRunStatusCmd = cli.Command{
	Name:    "status",
	Aliases: []string{"st"},
	Short:   "Retrieve the status of the given workflow run",
	Example: "cdsctl experimental workflow status <proj_key> <workflow_run_id>",
	Ctx:     []cli.Arg{},
	Args: []cli.Arg{
		{Name: "proj_key"},
		{Name: "workflow_run_id"},
	},
	Mcp: true,
}

func workflowRunStatusFunc(v cli.Values) (interface{}, error) {
	projKey := v.GetString("proj_key")
	workflowRunID := v.GetString("workflow_run_id")
	run, err := client.WorkflowV2RunStatus(context.Background(), projKey, workflowRunID)
	if err != nil {
		return nil, err
	}

	result := struct {
		AdminMFA     bool                    `cli:"admin_mfa"`
		ID           string                  `cli:"id"`
		LastModified time.Time               `cli:"last_modified"`
		ProjectKey   string                  `cli:"project_key"`
		RunNumber    int64                   `cli:"run_number"`
		Started      time.Time               `cli:"started"`
		Status       sdk.V2WorkflowRunStatus `cli:"status"`
		Username     string                  `cli:"username"`
		WorkflowName string                  `cli:"workflow_name"`
		HookEventID  string                  `cli:"hook_event_id"`
	}{
		ID:           run.ID,
		LastModified: run.LastModified,
		ProjectKey:   run.ProjectKey,
		RunNumber:    run.RunNumber,
		Started:      run.Started,
		Status:       run.Status,
		WorkflowName: run.WorkflowName,
		HookEventID:  run.RunEvent.HookEventID,
	}
	if run.Initiator != nil {
		result.AdminMFA = run.Initiator.IsAdminWithMFA
		result.Username = run.Initiator.Username()
	}
	return result, nil
}

var workflowRunStopCmd = cli.Command{
	Name:    "stop",
	Aliases: []string{""},
	Short:   "Stop the workflow run",
	Example: "cdsctl experimental workflow stop <proj_key> <workflow_run_id>",
	Ctx:     []cli.Arg{},
	Args: []cli.Arg{
		{Name: "proj_key"},
		{Name: "workflow_run_id"},
	},
}

func workflowRunStopFunc(v cli.Values) error {
	projKey := v.GetString("proj_key")
	workflowRunID := v.GetString("workflow_run_id")
	if err := client.WorkflowV2Stop(context.Background(), projKey, workflowRunID); err != nil {
		return err
	}
	fmt.Printf("Workflow run %s has been stopped\n", workflowRunID)
	return nil
}

var workflowV2RunDeleteCmd = cli.Command{
	Name:    "delete",
	Aliases: []string{"remove", "rm"},
	Short:   "Delete a workflow run",
	Example: "cdsctl X workflow run delete <proj_key> <run_identifier>",
	Ctx:     []cli.Arg{},
	Args: []cli.Arg{
		{Name: "proj_key"},
		{Name: "run_identifier"},
	},
}

func workflowV2RunDeleteFunc(v cli.Values) error {
	projKey := v.GetString("proj_key")
	runIdentifier := v.GetString("run_identifier")
	return client.WorkflowV2RunDelete(context.Background(), projKey, runIdentifier)
}

var workflowRunCmd = cli.Command{
	Name:    "run",
	Aliases: []string{"start"},
	Short:   "Start a new workflow",
	Example: "cdsctl workflow run <proj_key> <vcs_identifier> <repo_identifier> <workflow_name>",
	Ctx:     []cli.Arg{},
	Args: []cli.Arg{
		{Name: "proj_key"},
		{Name: "vcs_identifier"},
		{Name: "repo_identifier"},
		{Name: "workflow_name"},
	},
	Flags: []cli.Flag{
		{
			Name: "branch",
		},
		{
			Name: "tag",
		},
		{
			Name: "commit",
		},
		{
			Name: "workflow-branch",
		},
		{
			Name: "workflow-tag",
		},
		{
			Name: "fork",
		},
		{
			Name: "inputs",
		},
		{
			Name: "inputs-file",
		},
	},
}

func workflowRunFunc(v cli.Values) (interface{}, error) {
	projKey := v.GetString("proj_key")
	vcsId := v.GetString("vcs_identifier")
	repoId := v.GetString("repo_identifier")
	wkfName := v.GetString("workflow_name")
	destBranch := v.GetString("branch")
	destTag := v.GetString("tag")
	destCommit := v.GetString("commit")
	workflowBranch := v.GetString("workflow-branch")
	workflowTag := v.GetString("workflow-tag")
	targetRepo := v.GetString("fork")

	if destBranch != "" && destTag != "" {
		return nil, fmt.Errorf("you cannot use branch and tag together")
	}

	if workflowBranch != "" && workflowTag != "" {
		return nil, fmt.Errorf("you cannot use workflow-branch and workflow-tag together")
	}

	payload := sdk.V2WorkflowRunManualRequest{
		Branch:           destBranch,
		Tag:              destTag,
		Sha:              destCommit,
		WorkflowBranch:   workflowBranch,
		WorkflowTag:      workflowTag,
		TargetRepository: targetRepo,
	}

	if v.GetString("inputs") != "" {
		var inputs sdk.V2WorkflowRunJobInputs
		if err := json.Unmarshal([]byte(v.GetString("inputs")), &inputs); err != nil {
			return nil, fmt.Errorf("unable to parse inputs: %v", err)
		}
		payload.JobInputs = inputs
	} else if v.GetString("inputs-file") != "" {
		bts, err := os.ReadFile(v.GetString("inputs-file"))
		if err != nil {
			return nil, fmt.Errorf("unable to read file %s: %v", v.GetString("inputs-file"), err)
		}
		var inputs sdk.V2WorkflowRunJobInputs
		if err := yaml.Unmarshal(bts, &inputs); err != nil {
			return nil, fmt.Errorf("unable to parse inputs: %v", err)
		}
		payload.JobInputs = inputs
	}

	runResp, err := client.WorkflowV2Run(context.Background(), projKey, vcsId, repoId, wkfName, payload)
	if err != nil {
		return nil, err
	}

	type run struct {
		Workflow  string `json:"workflow" cli:"workflow"`
		RunNumber int64  `json:"run_number" cli:"run_number"`
		RunID     string `json:"run_id" cli:"run_id"`
		Error     string `json:"error" cli:"error"`
		UIUrl     string `json:"uri_url" cli:"ui_url"`
	}

	retry := 0
	for {
		event, err := client.ProjectRepositoryEvent(context.Background(), projKey, vcsId, repoId, runResp.HookEventUUID)
		if err != nil {
			return nil, err
		}
		if event.Status == sdk.HookEventStatusDone {
			if len(event.WorkflowHooks) == 1 {
				return run{
					Workflow:  wkfName,
					RunNumber: event.WorkflowHooks[0].RunNumber,
					RunID:     event.WorkflowHooks[0].RunID,
					UIUrl:     fmt.Sprintf("%s/project/%s/run/%s", runResp.UIUrl, projKey, event.WorkflowHooks[0].RunID),
				}, nil
			}
			return nil, fmt.Errorf("workflow did not start")
		}
		if event.Status == sdk.HookEventStatusError || event.Status == sdk.HookEventStatusSkipped {
			return run{
				Error: event.LastError,
			}, nil
		}
		retry++
		if retry > 90 {
			return nil, fmt.Errorf("workflow take too much time to start")
		}
		time.Sleep(1 * time.Second)
	}
}

var workflowRestartCmd = cli.Command{
	Name:    "restart",
	Short:   "Restart workflow failed jobs",
	Example: "cdsctl workflow restart <proj_key> <workflow_run_id>",
	Ctx:     []cli.Arg{},
	Args: []cli.Arg{
		{Name: "proj_key"},
		{Name: "workflow_run_id"},
	},
	Flags: []cli.Flag{
		{
			Name: "inputs",
		},
		{
			Name: "inputs-file",
		},
	},
}

func workflowRestartFunc(v cli.Values) error {
	projKey := v.GetString("proj_key")
	workflowRunID := v.GetString("workflow_run_id")
	if v.GetString("inputs") == "" && v.GetString("inputs-file") == "" {
		run, err := client.WorkflowV2Restart(context.Background(), projKey, workflowRunID)
		if err != nil {
			return err
		}
		fmt.Printf("Worflow %s #%d.%d restarted", run.WorkflowName, run.RunNumber, run.RunAttempt)
	} else {
		payload := sdk.V2WorkflowRunTriggerJobsRequest{}
		if v.GetString("inputs") != "" {
			var inputs sdk.V2WorkflowRunJobInputs
			if err := json.Unmarshal([]byte(v.GetString("inputs")), &inputs); err != nil {
				return fmt.Errorf("unable to parse inputs: %v", err)
			}
			payload.JobInputs = inputs

		} else if v.GetString("inputs-file") != "" {
			bts, err := os.ReadFile(v.GetString("inputs-file"))
			if err != nil {
				return fmt.Errorf("unable to read file %s: %v", v.GetString("inputs-file"), err)
			}
			var inputs sdk.V2WorkflowRunJobInputs
			if err := yaml.Unmarshal(bts, &inputs); err != nil {
				return fmt.Errorf("unable to parse inputs: %v", err)
			}
			payload.JobInputs = inputs
		}
		run, err := client.WorkflowV2JobsStart(context.Background(), projKey, workflowRunID, payload)
		if err != nil {
			return err
		}
		fmt.Printf("Workflow %s #%d.%d restarted", run.WorkflowName, run.RunNumber, run.RunAttempt)
	}

	return nil
}
