import { queryOptions } from "@tanstack/react-query";
import { api } from "../api";

export const meegoKeys = {
  all: (wsId: string) => ["meego", wsId] as const,
  status: (wsId: string) => [...meegoKeys.all(wsId), "status"] as const,
  bindings: (wsId: string) => [...meegoKeys.all(wsId), "bindings"] as const,
  spaces: (wsId: string, query: string) => [...meegoKeys.all(wsId), "spaces", query] as const,
  types: (wsId: string, projectKey: string) =>
    [...meegoKeys.all(wsId), "types", projectKey] as const,
  fields: (wsId: string, projectKey: string, workItemTypeKey: string) =>
    [...meegoKeys.all(wsId), "fields", projectKey, workItemTypeKey] as const,
  sprints: (wsId: string, projectKey: string) =>
    [...meegoKeys.all(wsId), "sprints", projectKey] as const,
  bindingWorkItems: (wsId: string, bindingId: string) =>
    [...meegoKeys.all(wsId), "binding-work-items", bindingId] as const,
  members: (wsId: string) => [...meegoKeys.all(wsId), "members"] as const,
  issueLink: (wsId: string, issueId: string) =>
    [...meegoKeys.all(wsId), "issue-link", issueId] as const,
};

export const meegoStatusOptions = (wsId: string) =>
  queryOptions({
    queryKey: meegoKeys.status(wsId),
    queryFn: () => api.getMeegoStatus(),
    enabled: !!wsId,
  });

export const meegoBindingsOptions = (wsId: string) =>
  queryOptions({
    queryKey: meegoKeys.bindings(wsId),
    queryFn: () => api.listMeegoBindings(),
    enabled: !!wsId,
  });

export const meegoSpacesOptions = (wsId: string, query: string, enabled = true) =>
  queryOptions({
    queryKey: meegoKeys.spaces(wsId, query),
    queryFn: () => api.searchMeegoSpaces(query),
    enabled: !!wsId && enabled,
    staleTime: 60_000,
  });

export const meegoWorkItemTypesOptions = (wsId: string, projectKey: string) =>
  queryOptions({
    queryKey: meegoKeys.types(wsId, projectKey),
    queryFn: () => api.listMeegoWorkItemTypes(projectKey),
    enabled: !!wsId && !!projectKey,
    staleTime: 60_000,
  });

export const meegoFieldsOptions = (
  wsId: string,
  projectKey: string,
  workItemTypeKey: string,
  enabled = true,
) =>
  queryOptions({
    queryKey: meegoKeys.fields(wsId, projectKey, workItemTypeKey),
    queryFn: () => api.listMeegoFields(projectKey, workItemTypeKey),
    enabled: !!wsId && !!projectKey && !!workItemTypeKey && enabled,
    staleTime: 60_000,
  });

export const meegoSprintsOptions = (wsId: string, projectKey: string, enabled = true) =>
  queryOptions({
    queryKey: meegoKeys.sprints(wsId, projectKey),
    queryFn: () => api.listMeegoSprints(projectKey),
    enabled: !!wsId && !!projectKey && enabled,
    staleTime: 60_000,
  });

export const meegoBindingWorkItemsOptions = (
  wsId: string,
  bindingId: string,
  enabled = true,
) =>
  queryOptions({
    queryKey: meegoKeys.bindingWorkItems(wsId, bindingId),
    queryFn: () => api.listMeegoBindingWorkItems(bindingId),
    enabled: !!wsId && !!bindingId && enabled,
    staleTime: 30_000,
  });

export const meegoMemberMappingsOptions = (wsId: string, enabled = true) =>
  queryOptions({
    queryKey: meegoKeys.members(wsId),
    queryFn: () => api.listMeegoMemberMappings(),
    enabled: !!wsId && enabled,
    staleTime: 60_000,
  });

export const meegoIssueLinkOptions = (wsId: string, issueId: string, enabled = true) =>
  queryOptions({
    queryKey: meegoKeys.issueLink(wsId, issueId),
    queryFn: () => api.getIssueMeegoLink(issueId),
    enabled: !!wsId && !!issueId && enabled,
  });
