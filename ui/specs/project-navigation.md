# Specification: Project Navigation

## Overview

A project gathers two generations of CDS: the **as-code** side (workflows defined in repositories,
their runs, the project settings) which is the default, and the **legacy** side (CDS v1 workflows,
applications, pipelines and environments) which is still supported. This document describes how a
user moves within a project and from one project to another.

---

## 1 — Activity Bar

The left bar of a project gives one entry per section, in this order:

| Section | Page |
|---|---|
| Workflow runs | the run list, and the runs themselves |
| Explore | the repositories of the project and their entities |
| Resources | the resources used by the jobs, only where they are visible (see [job-resource-report.md](../../specs/job-resource-report.md) §4.1) |
| Settings | the settings of the project |
| Legacy | the home of the legacy side, from which its workflows, applications, pipelines and environments are reached |

The legacy entry is marked `v1` and is offered whenever the project can be read through the legacy
permissions. It stays active on every legacy page.

Workflow runs and Explore reopen the page last visited in that section for the project. Clicking
Workflow runs again while on that page goes back to the last filters of the run list.

---

## 2 — Project Home

Opening a project (`/project/<key>`) leads to its run list. The legacy home has its own address
(`/project/<key>/legacy`), its tabs being given by the `tab` query parameter.

- A link to the project carrying a query parameter of the legacy home (`tab`, `workflow`, `run`,
  `node`, `wpipeline`) is a link to the legacy home and opens it, parameters included.
- A project that the user can only read through the legacy permissions opens on its legacy home,
  whatever the as-code page asked for.
- A project without a legacy side opens its run list when its legacy home is asked for.

---

## 3 — Switching Project

The project selector of the navbar keeps the user on the same section of the newly picked project:

| On | Leads to |
|---|---|
| the run list or a run | the run list |
| Explore, at any depth | the Explore overview |
| Resources | Resources, keeping the filters that apply to any project: period, view, waste and whether all jobs are listed |
| Settings | Settings |
| a legacy page | the legacy home, keeping its tab when already on it |
| anywhere else | the project home |

Filters naming something of the previous project — a workflow, a repository, a ref — are dropped.
The page is always built again for the new project, never kept with what it showed of the previous
one, whichever way the project changes: the selector, a link, the history of the browser.
Where the section is not available on the new project, the rules of §2 apply: the resources page
falls back to the project home, an as-code page to the legacy home, the legacy home to the run list.

---

## 4 — Bookmarks

The navbar lists the user's bookmarks: projects, as-code workflows and legacy workflows. A project is
bookmarked with the star next to the project selector. An as-code workflow is bookmarked with the
star shown next to its name:

- on the page of each of its runs;
- on its definition in Explore.

The run list of a project lists, under **Bookmarks**, the bookmarked workflows of the project, each
one opening the run list filtered on it. Its star, shown when the line is hovered or focused, removes
the bookmark. A legacy workflow is bookmarked from its own page.

When the user has no bookmark yet, the navbar menu says where to add one.
