"use client";

import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import {
  AlertCircle,
  ArrowLeft,
  Check,
  Loader2,
  Plus,
  RefreshCw,
  Search,
  Trash2,
} from "@multica/ui/icons";
import { Button } from "@multica/ui/components/ui/button";
import { Input } from "@multica/ui/components/ui/input";
import { Label } from "@multica/ui/components/ui/label";
import { Switch } from "@multica/ui/components/ui/switch";
import { api } from "@multica/core/api";
import { useWorkspaceId } from "@multica/core/hooks";
import { isImeComposing } from "@multica/core/utils";
import { projectListOptions } from "@multica/core/projects/queries";
import {
  meegoKeys,
  meegoSpacesOptions,
  meegoWorkItemTypesOptions,
  type CreateMeegoBindingRequest,
  type MeegoFieldMapping,
  type MeegoProjectMappingMode,
  type MeegoSpace,
  type MeegoSpaceBinding,
  type MeegoStatusMapping,
  type MeegoSyncMode,
  type UpdateMeegoBindingRequest,
} from "@multica/core/meego";
import { useStatusOptions } from "../../issues/utils/status-options";
import { useT } from "../../i18n";
import { MeegoSyncPropertiesDialog } from "./meego-sync-properties-dialog";
import { SettingsCard, SettingsSection } from "./settings-layout";

interface MappingRow {
  id: string;
  source: string;
  target: string;
}

function recordToRows(rec?: Record<string, string>): MappingRow[] {
  if (!rec) return [];
  return Object.entries(rec).map(([source, target], idx) => ({
    id: `row-${idx}-${source}`,
    source,
    target,
  }));
}

function rowsToRecord(rows: MappingRow[]): Record<string, string> {
  const out: Record<string, string> = {};
  for (const row of rows) {
    const k = row.source.trim();
    const v = row.target.trim();
    if (k && v) {
      out[k] = v;
    }
  }
  return out;
}

function makeRowId(prefix: string): string {
  return `${prefix}-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
}

export function MeegoBindingEditor({
  binding,
  authenticated,
  onBack,
  onSaved,
}: {
  binding: MeegoSpaceBinding | null;
  authenticated: boolean;
  onBack: () => void;
  onSaved: () => void;
}) {
  const { t } = useT("settings");
  const wsId = useWorkspaceId();
  const qc = useQueryClient();
  const isEditing = binding !== null;

  const { data: projects = [] } = useQuery(projectListOptions(wsId));
  const statusOptions = useStatusOptions(wsId);

  // Step 1: Space & Work Item Type
  const [spaceQuery, setSpaceQuery] = useState("");
  const [submittedSpaceQuery, setSubmittedSpaceQuery] = useState("");
  const [hasSearchedSpaces, setHasSearchedSpaces] = useState(false);
  const [selectedSpace, setSelectedSpace] = useState<MeegoSpace | null>(
    binding
      ? {
          project_key: binding.meego_project_key,
          simple_name: binding.meego_simple_name,
          name: binding.meego_space_name,
          web_url: binding.meego_web_url,
        }
      : null,
  );
  const [manualProjectKey, setManualProjectKey] = useState(
    binding?.meego_project_key ?? "",
  );
  const [manualSimpleName, setManualSimpleName] = useState(
    binding?.meego_simple_name ?? "",
  );
  const [manualSpaceName, setManualSpaceName] = useState(
    binding?.meego_space_name ?? "",
  );
  const [workItemTypeKey, setWorkItemTypeKey] = useState(
    binding?.work_item_type_key ?? "story",
  );
  const [workItemTypeName, setWorkItemTypeName] = useState(
    binding?.work_item_type_name ?? "",
  );

  // Step 2: Status Mapping (with optional 1-click sample status peek)
  const [sampleStatusName, setSampleStatusName] = useState("");
  const [inboundRows, setInboundRows] = useState<MappingRow[]>(() =>
    recordToRows(binding?.status_mapping?.inbound),
  );
  const [outboundRows, setOutboundRows] = useState<MappingRow[]>(() =>
    recordToRows(binding?.status_mapping?.outbound),
  );

  // Step 3: Project Mapping & Sync Strategy
  const [projectMappingMode, setProjectMappingMode] =
    useState<MeegoProjectMappingMode>(
      binding?.project_mapping_mode ?? "fixed",
    );
  const [targetProjectId, setTargetProjectId] = useState(
    binding?.project_id ?? "",
  );
  const [syncMode, setSyncMode] = useState<MeegoSyncMode>(
    binding?.sync_mode ?? "manual",
  );
  const [assigneeRole, setAssigneeRole] = useState(
    binding?.field_mapping?.assignee_role ?? "",
  );
  const [mqlFilter, setMqlFilter] = useState(binding?.mql_filter ?? "");
  const [syncLimit, setSyncLimit] = useState(
    String(binding?.sync_limit ?? 50),
  );
  const [pollInterval, setPollInterval] = useState(
    String(binding?.poll_interval_seconds ?? 120),
  );
  const [syncCommentsInbound, setSyncCommentsInbound] = useState(
    binding?.sync_comments_inbound ?? true,
  );
  const [syncCommentsOutbound, setSyncCommentsOutbound] = useState(
    binding?.sync_comments_outbound ?? false,
  );
  const [syncStatusOutbound, setSyncStatusOutbound] = useState(
    binding?.sync_status_outbound ?? false,
  );

  // Preserved mapped properties (managed via Properties -> Sync from Meego).
  const [syncedProperties, setSyncedProperties] = useState<
    Record<string, string> | undefined
  >(binding?.field_mapping?.properties);
  const [suggestedSprintField, setSuggestedSprintField] = useState(
    binding?.field_mapping?.sprint_field ?? "",
  );
  const [syncPropsOpen, setSyncPropsOpen] = useState(false);

  const effectiveProjectKey =
    selectedSpace?.project_key || manualProjectKey.trim();

  const {
    data: spaces = [],
    isFetching: spacesFetching,
    error: spacesError,
    refetch: refetchSpaces,
  } = useQuery(
    meegoSpacesOptions(wsId, submittedSpaceQuery, !isEditing && authenticated),
  );

  const handleSearchSpaces = () => {
    const trimmed = spaceQuery.trim();
    setHasSearchedSpaces(true);
    if (trimmed === submittedSpaceQuery) {
      void refetchSpaces();
    } else {
      setSubmittedSpaceQuery(trimmed);
    }
  };

  const { data: workItemTypes = [], isFetching: typesFetching } = useQuery(
    meegoWorkItemTypesOptions(wsId, effectiveProjectKey),
  );

  const sampleStatusMutation = useMutation({
    mutationFn: () =>
      api.getMeegoSample(effectiveProjectKey, {
        work_item_type_key: workItemTypeKey.trim() || "story",
        simple_name:
          selectedSpace?.simple_name || manualSimpleName.trim() || undefined,
      }),
    onSuccess: (res) => {
      if (res.suggested_mapping.sprint_field && !suggestedSprintField) {
        setSuggestedSprintField(res.suggested_mapping.sprint_field);
      }
      if (res.sample?.status_name) {
        setSampleStatusName(res.sample.status_name);
        toast.success(
          t(($) => $.meego.toast_sample_loaded, {
            id: res.sample.work_item_id,
          }),
        );
      } else {
        toast.info(t(($) => $.meego.toast_sample_no_item));
      }
    },
    onError: (err) => {
      toast.error(
        err instanceof Error
          ? err.message
          : t(($) => $.meego.toast_sample_failed),
      );
    },
  });

  const saveMutation = useMutation({
    mutationFn: async () => {
      const fieldMapping: MeegoFieldMapping = {
        title: binding?.field_mapping?.title || "name",
        description: binding?.field_mapping?.description || "description",
        priority: binding?.field_mapping?.priority || "priority",
        assignee_role: assigneeRole.trim() || undefined,
        sprint_field: suggestedSprintField.trim() || undefined,
        properties: syncedProperties,
      };
      const statusMapping: MeegoStatusMapping = {
        inbound: rowsToRecord(inboundRows),
        outbound: rowsToRecord(outboundRows),
      };
      const limitNum = Number.parseInt(syncLimit, 10);
      const pollNum = Number.parseInt(pollInterval, 10);

      if (isEditing && binding) {
        const payload: UpdateMeegoBindingRequest = {
          project_id:
            projectMappingMode === "fixed" && targetProjectId
              ? targetProjectId
              : null,
          clear_project: projectMappingMode === "sprint" || !targetProjectId,
          meego_simple_name: manualSimpleName.trim(),
          meego_space_name:
            manualSpaceName.trim() ||
            manualSimpleName.trim() ||
            binding.meego_project_key,
          work_item_type_name:
            workItemTypeName.trim() || binding.work_item_type_name,
          mql_filter: mqlFilter.trim(),
          sync_limit: Number.isFinite(limitNum) ? limitNum : 50,
          poll_interval_seconds: Number.isFinite(pollNum) ? pollNum : 120,
          sync_mode: syncMode,
          project_mapping_mode: projectMappingMode,
          sync_comments_inbound: syncCommentsInbound,
          sync_comments_outbound: syncCommentsOutbound,
          sync_status_outbound: syncStatusOutbound,
          status_mapping: statusMapping,
          field_mapping: fieldMapping,
        };
        return api.updateMeegoBinding(binding.id, payload);
      }

      const payload: CreateMeegoBindingRequest = {
        project_id:
          projectMappingMode === "fixed" && targetProjectId
            ? targetProjectId
            : null,
        meego_project_key: effectiveProjectKey,
        meego_simple_name:
          selectedSpace?.simple_name || manualSimpleName.trim(),
        meego_space_name:
          selectedSpace?.name ||
          manualSpaceName.trim() ||
          manualSimpleName.trim() ||
          effectiveProjectKey,
        meego_web_url: selectedSpace?.web_url || "",
        work_item_type_key: workItemTypeKey.trim() || "story",
        work_item_type_name:
          workItemTypeName.trim() || t(($) => $.meego.default_type_name),
        mql_filter: mqlFilter.trim(),
        sync_limit: Number.isFinite(limitNum) ? limitNum : 50,
        poll_interval_seconds: Number.isFinite(pollNum) ? pollNum : 120,
        enabled: true,
        sync_mode: syncMode,
        project_mapping_mode: projectMappingMode,
        sync_comments_inbound: syncCommentsInbound,
        sync_comments_outbound: syncCommentsOutbound,
        sync_status_outbound: syncStatusOutbound,
        status_mapping: statusMapping,
        field_mapping: fieldMapping,
      };
      return api.createMeegoBinding(payload);
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: meegoKeys.bindings(wsId) });
      toast.success(
        isEditing
          ? t(($) => $.meego.toast_updated)
          : t(($) => $.meego.toast_created),
      );
      onSaved();
    },
    onError: (err) => {
      toast.error(
        err instanceof Error
          ? err.message
          : isEditing
            ? t(($) => $.meego.toast_update_failed)
            : t(($) => $.meego.toast_create_failed),
      );
    },
  });

  const handleSelectSpace = (space: MeegoSpace) => {
    setSelectedSpace(space);
    setManualProjectKey(space.project_key);
    setManualSimpleName(space.simple_name);
    setManualSpaceName(space.name);
  };

  const handleSubmit = () => {
    if (!effectiveProjectKey) {
      toast.error(t(($) => $.meego.toast_project_key_required));
      return;
    }
    saveMutation.mutate();
  };

  const defaultMulticaStatus = statusOptions[0]?.key ?? "todo";
  const syncedPropertyCount = Object.keys(syncedProperties ?? {}).length;

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2">
          <Button type="button" variant="ghost" size="sm" onClick={onBack}>
            <ArrowLeft className="mr-1.5 size-4" />
            {t(($) => $.meego.back_to_list)}
          </Button>
          <span className="text-title-sm font-semibold text-foreground">
            {isEditing
              ? t(($) => $.meego.editor_edit_title)
              : t(($) => $.meego.editor_create_title)}
          </span>
        </div>
        <div className="flex items-center gap-2">
          <Button type="button" variant="outline" size="sm" onClick={onBack}>
            {t(($) => $.meego.cancel)}
          </Button>
          <Button
            type="button"
            size="sm"
            onClick={handleSubmit}
            disabled={!effectiveProjectKey || saveMutation.isPending}
          >
            {saveMutation.isPending && (
              <Loader2 className="mr-1.5 size-3.5 animate-spin motion-reduce:animate-none" />
            )}
            {isEditing
              ? t(($) => $.meego.save_binding)
              : t(($) => $.meego.connect_button)}
          </Button>
        </div>
      </div>

      {/* Step 1: Space & Work Item Type */}
      <SettingsSection
        title={t(($) => $.meego.step_space_title)}
        description={t(($) => $.meego.step_space_description)}
      >
        <SettingsCard>
          <div className="space-y-4 p-4">
            {!isEditing && (
              <div className="space-y-2">
                <Label htmlFor="meego-space-search">
                  {t(($) => $.meego.search_label)}
                </Label>
                <div className="flex gap-2">
                  <Input
                    id="meego-space-search"
                    placeholder={t(($) => $.meego.search_placeholder)}
                    value={spaceQuery}
                    onChange={(e) => setSpaceQuery(e.target.value)}
                    onKeyDown={(e) => {
                      if (isImeComposing(e)) return;
                      if (e.key === "Enter") {
                        e.preventDefault();
                        handleSearchSpaces();
                      }
                    }}
                  />
                  <Button
                    type="button"
                    variant="outline"
                    onClick={handleSearchSpaces}
                    disabled={!authenticated || spacesFetching}
                  >
                    {spacesFetching ? (
                      <Loader2 className="size-4 animate-spin motion-reduce:animate-none" />
                    ) : (
                      <Search className="size-4" />
                    )}
                    <span className="ml-1.5">
                      {t(($) => $.meego.search_button)}
                    </span>
                  </Button>
                </div>

                {spacesError && (
                  <div className="flex items-start gap-2 rounded-md border border-border bg-muted/40 px-3 py-2 text-caption text-destructive">
                    <AlertCircle className="mt-0.5 size-3.5 shrink-0" />
                    <span className="break-all">
                      {spacesError instanceof Error
                        ? spacesError.message
                        : t(($) => $.meego.search_failed)}
                    </span>
                  </div>
                )}

                {hasSearchedSpaces &&
                  !spacesFetching &&
                  !spacesError &&
                  spaces.length === 0 && (
                    <p className="text-caption text-muted-foreground">
                      {t(($) => $.meego.search_empty_hint)}
                    </p>
                  )}

                {spaces.length > 0 && (
                  <div className="max-h-44 divide-y divide-border overflow-y-auto rounded-md border border-border">
                    {spaces.map((space) => {
                      const active =
                        selectedSpace?.project_key === space.project_key;
                      return (
                        <button
                          key={space.project_key}
                          type="button"
                          onClick={() => handleSelectSpace(space)}
                          className="flex w-full items-center justify-between px-3 py-2 text-left text-body hover:bg-muted/60"
                        >
                          <div className="min-w-0">
                            <div className="truncate font-medium text-foreground">
                              {space.name}
                            </div>
                            <div className="truncate text-caption text-muted-foreground">
                              {`${space.simple_name} · ${space.project_key}`}
                            </div>
                          </div>
                          {active && (
                            <Check className="size-4 shrink-0 text-foreground" />
                          )}
                        </button>
                      );
                    })}
                  </div>
                )}
              </div>
            )}

            <div className="grid gap-3 sm:grid-cols-3">
              <div className="space-y-1.5">
                <Label htmlFor="meego-project-key">
                  {t(($) => $.meego.project_key_label)}
                </Label>
                <Input
                  id="meego-project-key"
                  disabled={isEditing}
                  placeholder={t(($) => $.meego.project_key_placeholder)}
                  value={manualProjectKey}
                  onChange={(e) => {
                    setSelectedSpace(null);
                    setManualProjectKey(e.target.value);
                  }}
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="meego-simple-name">
                  {t(($) => $.meego.simple_name_label)}
                </Label>
                <Input
                  id="meego-simple-name"
                  placeholder={t(($) => $.meego.simple_name_placeholder)}
                  value={manualSimpleName}
                  onChange={(e) => setManualSimpleName(e.target.value)}
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="meego-space-name">
                  {t(($) => $.meego.space_name_label)}
                </Label>
                <Input
                  id="meego-space-name"
                  placeholder={t(($) => $.meego.space_name_placeholder)}
                  value={manualSpaceName}
                  onChange={(e) => setManualSpaceName(e.target.value)}
                />
              </div>
            </div>

            <div className="grid gap-3 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor="meego-work-item-type">
                  {t(($) => $.meego.work_item_type_label)}
                </Label>
                {!isEditing && workItemTypes.length > 0 ? (
                  <select
                    id="meego-work-item-type"
                    className="flex h-9 w-full rounded-md border border-border bg-background px-3 text-body text-foreground"
                    value={workItemTypeKey}
                    onChange={(e) => {
                      const key = e.target.value;
                      setWorkItemTypeKey(key);
                      const found = workItemTypes.find(
                        (item) => item.type_key === key,
                      );
                      setWorkItemTypeName(found?.name ?? "");
                    }}
                  >
                    {workItemTypes.map((item) => (
                      <option key={item.type_key} value={item.type_key}>
                        {`${item.name} (${item.type_key})`}
                      </option>
                    ))}
                  </select>
                ) : (
                  <Input
                    id="meego-work-item-type"
                    disabled={isEditing}
                    placeholder={
                      typesFetching
                        ? t(($) => $.meego.work_item_type_loading)
                        : t(($) => $.meego.work_item_type_placeholder)
                    }
                    value={workItemTypeKey}
                    onChange={(e) => setWorkItemTypeKey(e.target.value)}
                  />
                )}
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="meego-work-item-type-name">
                  {t(($) => $.meego.work_item_type_name_label)}
                </Label>
                <Input
                  id="meego-work-item-type-name"
                  placeholder={t(($) => $.meego.default_type_name)}
                  value={workItemTypeName}
                  onChange={(e) => setWorkItemTypeName(e.target.value)}
                />
              </div>
            </div>
          </div>
        </SettingsCard>
      </SettingsSection>

      {/* Step 2: Visual Status Mapping */}
      <SettingsSection
        title={t(($) => $.meego.step_status_title)}
        description={t(($) => $.meego.step_status_description)}
        action={
          effectiveProjectKey ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={sampleStatusMutation.isPending}
              onClick={() => sampleStatusMutation.mutate()}
            >
              {sampleStatusMutation.isPending ? (
                <Loader2 className="mr-1.5 size-3.5 animate-spin motion-reduce:animate-none" />
              ) : (
                <RefreshCw className="mr-1.5 size-3.5" />
              )}
              {t(($) => $.meego.sample_fetch_latest)}
            </Button>
          ) : undefined
        }
      >
        <SettingsCard>
          <div className="space-y-5 p-4">
            {/* Inbound Status Mapping */}
            <div className="space-y-2">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <Label>{t(($) => $.meego.status_inbound_label)}</Label>
                <div className="flex items-center gap-1.5">
                  {sampleStatusName &&
                    !inboundRows.some(
                      (r) => r.source.trim() === sampleStatusName,
                    ) && (
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        onClick={() =>
                          setInboundRows((prev) => [
                            ...prev,
                            {
                              id: makeRowId("in"),
                              source: sampleStatusName,
                              target: defaultMulticaStatus,
                            },
                          ])
                        }
                      >
                        <Plus className="mr-1 size-3.5" />
                        {t(($) => $.meego.add_sample_status, {
                          status: sampleStatusName,
                        })}
                      </Button>
                    )}
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={() =>
                      setInboundRows((prev) => [
                        ...prev,
                        {
                          id: makeRowId("in"),
                          source: "",
                          target: defaultMulticaStatus,
                        },
                      ])
                    }
                  >
                    <Plus className="mr-1 size-3.5" />
                    {t(($) => $.meego.add_mapping_row)}
                  </Button>
                </div>
              </div>
              {inboundRows.length === 0 ? (
                <p className="text-caption text-muted-foreground">
                  {t(($) => $.meego.status_mapping_default_hint)}
                </p>
              ) : (
                <div className="space-y-2">
                  {inboundRows.map((row) => (
                    <div
                      key={row.id}
                      className="grid grid-cols-1 gap-2 sm:grid-cols-[1fr_1fr_auto]"
                    >
                      <Input
                        className="h-8"
                        placeholder={t(($) => $.meego.meego_status_placeholder)}
                        value={row.source}
                        onChange={(e) =>
                          setInboundRows((prev) =>
                            prev.map((r) =>
                              r.id === row.id
                                ? { ...r, source: e.target.value }
                                : r,
                            ),
                          )
                        }
                      />
                      <select
                        className="flex h-8 w-full rounded-md border border-border bg-background px-2 text-body text-foreground"
                        value={row.target}
                        onChange={(e) =>
                          setInboundRows((prev) =>
                            prev.map((r) =>
                              r.id === row.id
                                ? { ...r, target: e.target.value }
                                : r,
                            ),
                          )
                        }
                      >
                        {statusOptions.map((opt) => (
                          <option key={opt.key} value={opt.key}>
                            {opt.label}
                          </option>
                        ))}
                      </select>
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-sm"
                        aria-label={t(($) => $.meego.remove_row_aria)}
                        onClick={() =>
                          setInboundRows((prev) =>
                            prev.filter((r) => r.id !== row.id),
                          )
                        }
                      >
                        <Trash2 className="size-3.5 text-muted-foreground" />
                      </Button>
                    </div>
                  ))}
                </div>
              )}
            </div>

            {/* Outbound Status Mapping */}
            <div className="space-y-2 border-t border-border pt-4">
              <div className="flex items-center justify-between">
                <Label>{t(($) => $.meego.status_outbound_label)}</Label>
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  onClick={() =>
                    setOutboundRows((prev) => [
                      ...prev,
                      {
                        id: makeRowId("out"),
                        source: defaultMulticaStatus,
                        target: "",
                      },
                    ])
                  }
                >
                  <Plus className="mr-1 size-3.5" />
                  {t(($) => $.meego.add_mapping_row)}
                </Button>
              </div>
              {outboundRows.length > 0 && (
                <div className="space-y-2">
                  {outboundRows.map((row) => (
                    <div
                      key={row.id}
                      className="grid grid-cols-1 gap-2 sm:grid-cols-[1fr_1fr_auto]"
                    >
                      <select
                        className="flex h-8 w-full rounded-md border border-border bg-background px-2 text-body text-foreground"
                        value={row.source}
                        onChange={(e) =>
                          setOutboundRows((prev) =>
                            prev.map((r) =>
                              r.id === row.id
                                ? { ...r, source: e.target.value }
                                : r,
                            ),
                          )
                        }
                      >
                        {statusOptions.map((opt) => (
                          <option key={opt.key} value={opt.key}>
                            {opt.label}
                          </option>
                        ))}
                      </select>
                      <Input
                        className="h-8"
                        placeholder={t(
                          ($) => $.meego.meego_target_status_placeholder,
                        )}
                        value={row.target}
                        onChange={(e) =>
                          setOutboundRows((prev) =>
                            prev.map((r) =>
                              r.id === row.id
                                ? { ...r, target: e.target.value }
                                : r,
                            ),
                          )
                        }
                      />
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-sm"
                        aria-label={t(($) => $.meego.remove_row_aria)}
                        onClick={() =>
                          setOutboundRows((prev) =>
                            prev.filter((r) => r.id !== row.id),
                          )
                        }
                      >
                        <Trash2 className="size-3.5 text-muted-foreground" />
                      </Button>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
        </SettingsCard>
      </SettingsSection>

      {/* Step 3: Project Mapping & Sync Strategy */}
      <SettingsSection
        title={t(($) => $.meego.step_sync_title)}
        description={t(($) => $.meego.step_sync_description)}
      >
        <SettingsCard>
          <div className="space-y-4 p-4">
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor="meego-project-mapping-mode">
                  {t(($) => $.meego.project_mapping_mode_label)}
                </Label>
                <select
                  id="meego-project-mapping-mode"
                  className="flex h-9 w-full rounded-md border border-border bg-background px-3 text-body text-foreground"
                  value={projectMappingMode}
                  onChange={(e) =>
                    setProjectMappingMode(
                      e.target.value as MeegoProjectMappingMode,
                    )
                  }
                >
                  <option value="fixed">
                    {t(($) => $.meego.project_mapping_fixed)}
                  </option>
                  <option value="sprint">
                    {t(($) => $.meego.project_mapping_sprint)}
                  </option>
                </select>
              </div>

              {projectMappingMode === "fixed" ? (
                <div className="space-y-1.5">
                  <Label htmlFor="meego-target-project">
                    {t(($) => $.meego.target_project_label)}
                  </Label>
                  <select
                    id="meego-target-project"
                    className="flex h-9 w-full rounded-md border border-border bg-background px-3 text-body text-foreground"
                    value={targetProjectId}
                    onChange={(e) => setTargetProjectId(e.target.value)}
                  >
                    <option value="">
                      {t(($) => $.meego.target_project_none)}
                    </option>
                    {projects.map((p) => (
                      <option key={p.id} value={p.id}>
                        {p.title}
                      </option>
                    ))}
                  </select>
                </div>
              ) : (
                <div className="space-y-1.5">
                  <Label htmlFor="meego-assignee-role">
                    {t(($) => $.meego.map_field_assignee_role)}
                  </Label>
                  <Input
                    id="meego-assignee-role"
                    placeholder={t(($) => $.meego.assignee_role_placeholder)}
                    value={assigneeRole}
                    onChange={(e) => setAssigneeRole(e.target.value)}
                  />
                </div>
              )}
            </div>

            <div className="grid gap-3 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor="meego-sync-mode">
                  {t(($) => $.meego.sync_mode_label)}
                </Label>
                <select
                  id="meego-sync-mode"
                  className="flex h-9 w-full rounded-md border border-border bg-background px-3 text-body text-foreground"
                  value={syncMode}
                  onChange={(e) => setSyncMode(e.target.value as MeegoSyncMode)}
                >
                  <option value="manual">
                    {t(($) => $.meego.sync_mode_manual)}
                  </option>
                  <option value="active_only">
                    {t(($) => $.meego.sync_mode_active_only)}
                  </option>
                  <option value="auto_pull">
                    {t(($) => $.meego.sync_mode_auto_pull)}
                  </option>
                </select>
              </div>

              {projectMappingMode === "fixed" && (
                <div className="space-y-1.5">
                  <Label htmlFor="meego-assignee-role">
                    {t(($) => $.meego.map_field_assignee_role)}
                  </Label>
                  <Input
                    id="meego-assignee-role"
                    placeholder={t(($) => $.meego.assignee_role_placeholder)}
                    value={assigneeRole}
                    onChange={(e) => setAssigneeRole(e.target.value)}
                  />
                </div>
              )}
            </div>

            {syncMode !== "manual" && (
              <div className="grid gap-3 sm:grid-cols-3">
                <div className="space-y-1.5">
                  <Label htmlFor="meego-poll-interval">
                    {t(($) => $.meego.poll_interval_label)}
                  </Label>
                  <Input
                    id="meego-poll-interval"
                    type="number"
                    min={30}
                    max={86400}
                    value={pollInterval}
                    onChange={(e) => setPollInterval(e.target.value)}
                  />
                </div>
                {syncMode === "auto_pull" && (
                  <>
                    <div className="space-y-1.5">
                      <Label htmlFor="meego-sync-limit">
                        {t(($) => $.meego.sync_limit_label)}
                      </Label>
                      <Input
                        id="meego-sync-limit"
                        type="number"
                        min={1}
                        max={50}
                        value={syncLimit}
                        onChange={(e) => setSyncLimit(e.target.value)}
                      />
                    </div>
                    <div className="space-y-1.5">
                      <Label htmlFor="meego-mql-filter">
                        {t(($) => $.meego.mql_filter_label)}
                      </Label>
                      <Input
                        id="meego-mql-filter"
                        placeholder={t(($) => $.meego.mql_filter_placeholder)}
                        value={mqlFilter}
                        onChange={(e) => setMqlFilter(e.target.value)}
                      />
                    </div>
                  </>
                )}
              </div>
            )}

            <div className="space-y-2.5 rounded-md border border-border p-3">
              <div className="flex items-center justify-between gap-4">
                <Label
                  htmlFor="meego-sync-comments-in"
                  className="cursor-pointer"
                >
                  {t(($) => $.meego.sync_comments_inbound)}
                </Label>
                <Switch
                  id="meego-sync-comments-in"
                  checked={syncCommentsInbound}
                  onCheckedChange={setSyncCommentsInbound}
                />
              </div>
              <div className="flex items-center justify-between gap-4">
                <Label
                  htmlFor="meego-sync-status-out"
                  className="cursor-pointer"
                >
                  {t(($) => $.meego.sync_status_outbound)}
                </Label>
                <Switch
                  id="meego-sync-status-out"
                  checked={syncStatusOutbound}
                  onCheckedChange={setSyncStatusOutbound}
                />
              </div>
              <div className="flex items-center justify-between gap-4">
                <Label
                  htmlFor="meego-sync-comments-out"
                  className="cursor-pointer"
                >
                  {t(($) => $.meego.sync_comments_outbound)}
                </Label>
                <Switch
                  id="meego-sync-comments-out"
                  checked={syncCommentsOutbound}
                  onCheckedChange={setSyncCommentsOutbound}
                />
              </div>
            </div>

            <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border bg-muted/30 px-3 py-2.5">
              <p className="text-caption text-muted-foreground">
                {syncedPropertyCount > 0
                  ? t(($) => $.meego.properties_sync_count_hint, {
                      count: syncedPropertyCount,
                    })
                  : t(($) => $.meego.properties_sync_hint)}
              </p>
              {isEditing && binding && (
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => setSyncPropsOpen(true)}
                >
                  <RefreshCw className="mr-1.5 size-3.5" />
                  {t(($) => $.meego.sync_props_trigger)}
                </Button>
              )}
            </div>
          </div>
        </SettingsCard>
      </SettingsSection>

      {isEditing && binding && (
        <MeegoSyncPropertiesDialog
          open={syncPropsOpen}
          onOpenChange={setSyncPropsOpen}
          bindings={[binding]}
          initialBindingId={binding.id}
          onSynced={(updatedBinding) => {
            setSyncedProperties(updatedBinding.field_mapping?.properties);
          }}
        />
      )}
    </div>
  );
}
