"use client";

import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import {
  AlertCircle,
  Check,
  Copy,
  ExternalLink,
  Loader2,
  Pencil,
  Plus,
  RefreshCw,
  Trash2,
} from "@multica/ui/icons";
import { Button } from "@multica/ui/components/ui/button";
import { Input } from "@multica/ui/components/ui/input";
import { Switch } from "@multica/ui/components/ui/switch";
import { copyText } from "@multica/ui/lib/clipboard";
import { api } from "@multica/core/api";
import { useWorkspaceId } from "@multica/core/hooks";
import { isImeComposing } from "@multica/core/utils";
import { useCurrentMember } from "@multica/core/permissions";
import { projectListOptions } from "@multica/core/projects/queries";
import { issueKeys } from "@multica/core/issues/queries";
import {
  meegoBindingsOptions,
  meegoKeys,
  meegoMemberMappingsOptions,
  meegoStatusOptions,
  type MeegoMemberMapping,
  type MeegoSpaceBinding,
  type MeegoSyncMode,
} from "@multica/core/meego";
import { useT } from "../../i18n";
import { openExternal } from "../../platform";
import { MeegoBindingEditor } from "./meego-binding-editor";
import {
  SettingsCard,
  SettingsReadOnlyNotice,
  SettingsRow,
  SettingsSection,
  SettingsTab,
} from "./settings-layout";

type EditorMode =
  | { kind: "list" }
  | { kind: "create" }
  | { kind: "edit"; binding: MeegoSpaceBinding };

export function MeegoTab() {
  const { t } = useT("settings");
  const wsId = useWorkspaceId();
  const qc = useQueryClient();
  const { role } = useCurrentMember(wsId);
  const isManager = role === "owner" || role === "admin";

  const [mode, setMode] = useState<EditorMode>({ kind: "list" });

  const {
    data: status,
    isLoading: statusLoading,
    refetch: refetchStatus,
  } = useQuery(meegoStatusOptions(wsId));

  const { data: bindings = [], isLoading: bindingsLoading } = useQuery(
    meegoBindingsOptions(wsId),
  );
  const { data: projects = [] } = useQuery(projectListOptions(wsId));

  const {
    data: memberMappings = [],
    isLoading: membersLoading,
    refetch: refetchMembers,
  } = useQuery(meegoMemberMappingsOptions(wsId, Boolean(status?.authenticated)));

  const toggleMutation = useMutation({
    mutationFn: ({ id, enabled }: { id: string; enabled: boolean }) =>
      api.updateMeegoBinding(id, { enabled }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: meegoKeys.bindings(wsId) });
    },
    onError: (err) => {
      toast.error(
        err instanceof Error
          ? err.message
          : t(($) => $.meego.toast_toggle_failed),
      );
    },
  });

  const deleteMutation = useMutation({
    mutationFn: (id: string) => api.deleteMeegoBinding(id),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: meegoKeys.bindings(wsId) });
      toast.success(t(($) => $.meego.toast_deleted));
    },
    onError: (err) => {
      toast.error(
        err instanceof Error
          ? err.message
          : t(($) => $.meego.toast_delete_failed),
      );
    },
  });

  const [syncingBindingId, setSyncingBindingId] = useState<string | null>(null);
  const syncMutation = useMutation({
    mutationFn: (id: string) => api.syncMeegoBinding(id),
    onMutate: (id) => {
      setSyncingBindingId(id);
    },
    onSuccess: (res) => {
      void qc.invalidateQueries({ queryKey: meegoKeys.bindings(wsId) });
      void qc.invalidateQueries({ queryKey: issueKeys.all(wsId) });
      toast.success(
        t(($) => $.meego.toast_synced, {
          synced: res.synced_issues,
          created: res.created_issues,
          updated: res.updated_issues,
          comments: res.synced_comments,
        }),
      );
    },
    onError: (err) => {
      void qc.invalidateQueries({ queryKey: meegoKeys.bindings(wsId) });
      toast.error(
        err instanceof Error ? err.message : t(($) => $.meego.toast_sync_failed),
      );
    },
    onSettled: () => {
      setSyncingBindingId(null);
    },
  });

  const saveMemberMutation = useMutation({
    mutationFn: ({
      userId,
      meegoUserKey,
      meegoName,
    }: {
      userId: string;
      meegoUserKey: string;
      meegoName?: string;
    }) =>
      api.upsertMeegoMemberMapping(userId, {
        meego_user_key: meegoUserKey,
        meego_name: meegoName,
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: meegoKeys.members(wsId) });
      toast.success(t(($) => $.meego.toast_member_saved));
    },
    onError: (err) => {
      toast.error(
        err instanceof Error
          ? err.message
          : t(($) => $.meego.toast_member_save_failed),
      );
    },
  });

  if (mode.kind !== "list") {
    return (
      <SettingsTab
        title={
          mode.kind === "edit"
            ? t(($) => $.meego.editor_edit_title)
            : t(($) => $.meego.editor_create_title)
        }
        scope="workspace"
        breadcrumb={t(($) => $.meego.tab_title)}
      >
        <MeegoBindingEditor
          binding={mode.kind === "edit" ? mode.binding : null}
          authenticated={Boolean(status?.authenticated)}
          onBack={() => setMode({ kind: "list" })}
          onSaved={() => setMode({ kind: "list" })}
        />
      </SettingsTab>
    );
  }

  const projectNameById = new Map(projects.map((p) => [p.id, p.title]));

  const syncModeLabel = (syncMode: MeegoSyncMode): string => {
    switch (syncMode) {
      case "active_only":
        return t(($) => $.meego.sync_mode_badge_active_only);
      case "auto_pull":
        return t(($) => $.meego.sync_mode_badge_auto_pull);
      default:
        return t(($) => $.meego.sync_mode_badge_manual);
    }
  };

  const handleCopyWebhook = async (webhookPath: string) => {
    const url =
      typeof window !== "undefined"
        ? `${window.location.origin}${webhookPath}`
        : webhookPath;
    const ok = await copyText(url);
    if (ok) {
      toast.success(t(($) => $.meego.toast_webhook_copied));
    }
  };

  const providerLabel = status?.plugin_id
    ? `${status.provider || "meego_plugin"} (${status.plugin_id}) · ${status.endpoint || "https://meego.larkoffice.com"}`
    : `${status?.provider || "meego_plugin"} · ${status?.endpoint || "https://meego.larkoffice.com"}`;

  return (
    <SettingsTab title={t(($) => $.meego.tab_title)} scope="workspace">
      {!isManager && <SettingsReadOnlyNotice wsId={wsId} />}

      {/* Connection Status */}
      <SettingsSection
        title={t(($) => $.meego.status_section_title)}
        description={t(($) => $.meego.status_section_description)}
      >
        <SettingsCard>
          <SettingsRow
            label={
              statusLoading
                ? t(($) => $.meego.status_checking)
                : status?.authenticated
                  ? t(($) => $.meego.status_connected)
                  : t(($) => $.meego.status_disconnected)
            }
            description={
              status?.authenticated
                ? providerLabel
                : status?.message || t(($) => $.meego.status_disconnected_hint)
            }
          >
            <div className="flex items-center gap-2">
              {status?.authenticated ? (
                <span className="inline-flex items-center gap-1 rounded-full bg-muted px-2.5 py-0.5 text-caption font-medium text-foreground">
                  <Check className="size-3.5" />
                  {t(($) => $.meego.status_ready)}
                </span>
              ) : (
                <span className="inline-flex items-center gap-1 rounded-full bg-muted px-2.5 py-0.5 text-caption font-medium text-destructive">
                  <AlertCircle className="size-3.5" />
                  {t(($) => $.meego.status_not_connected)}
                </span>
              )}
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => void refetchStatus()}
                disabled={statusLoading}
              >
                <RefreshCw className="mr-1.5 size-3.5" />
                {t(($) => $.meego.refresh)}
              </Button>
            </div>
          </SettingsRow>
        </SettingsCard>
      </SettingsSection>

      {/* Bindings Table */}
      <SettingsSection
        title={t(($) => $.meego.bindings_section_title)}
        description={t(($) => $.meego.bindings_section_description)}
        action={
          isManager ? (
            <Button
              type="button"
              size="sm"
              onClick={() => setMode({ kind: "create" })}
            >
              <Plus className="mr-1.5 size-3.5" />
              {t(($) => $.meego.add_binding_button)}
            </Button>
          ) : undefined
        }
      >
        <SettingsCard>
          {bindingsLoading ? (
            <div className="flex items-center justify-center py-8 text-body text-muted-foreground">
              <Loader2 className="mr-2 size-4 animate-spin motion-reduce:animate-none" />
              {t(($) => $.meego.loading)}
            </div>
          ) : bindings.length === 0 ? (
            <div className="px-4 py-8 text-center text-body text-muted-foreground">
              {t(($) => $.meego.bindings_empty)}
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full border-collapse text-left text-body">
                <thead>
                  <tr className="border-b border-surface-border bg-muted/30 text-caption font-medium text-muted-foreground">
                    <th className="px-4 py-2.5">
                      {t(($) => $.meego.table_col_space)}
                    </th>
                    <th className="px-3 py-2.5">
                      {t(($) => $.meego.table_col_project)}
                    </th>
                    <th className="px-3 py-2.5">
                      {t(($) => $.meego.table_col_sync)}
                    </th>
                    <th className="px-4 py-2.5 text-right">
                      {t(($) => $.meego.table_col_actions)}
                    </th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-surface-border">
                  {bindings.map((binding) => {
                    const title =
                      binding.meego_space_name ||
                      binding.meego_simple_name ||
                      binding.meego_project_key;
                    const typeLabel = binding.work_item_type_name
                      ? `${binding.work_item_type_name} (${binding.work_item_type_key})`
                      : binding.work_item_type_key;
                    const projectLabel =
                      binding.project_mapping_mode === "sprint"
                        ? t(($) => $.meego.project_mapping_badge_sprint)
                        : binding.project_id
                          ? (projectNameById.get(binding.project_id) ??
                            binding.project_id)
                          : t(($) => $.meego.project_mapping_badge_workspace);
                    const syncing = syncingBindingId === binding.id;

                    return (
                      <tr key={binding.id} className="align-top">
                        <td className="px-4 py-3">
                          <div className="flex items-center gap-1.5">
                            {binding.meego_web_url ? (
                              <button
                                type="button"
                                onClick={() =>
                                  openExternal(binding.meego_web_url)
                                }
                                className="inline-flex items-center gap-1 font-medium text-foreground underline-offset-4 hover:underline"
                              >
                                <span className="truncate">{title}</span>
                                <ExternalLink className="size-3 shrink-0 text-muted-foreground" />
                              </button>
                            ) : (
                              <span className="font-medium text-foreground">
                                {title}
                              </span>
                            )}
                            <span className="rounded-full bg-muted px-2 py-0.5 text-caption text-muted-foreground">
                              {typeLabel}
                            </span>
                          </div>
                          <div className="mt-0.5 text-caption text-muted-foreground">
                            {binding.meego_simple_name
                              ? `${binding.meego_simple_name} · ${binding.meego_project_key}`
                              : binding.meego_project_key}
                          </div>
                          {binding.last_sync_error && (
                            <div className="mt-1.5 flex items-start gap-1 text-caption text-destructive">
                              <AlertCircle className="mt-0.5 size-3.5 shrink-0" />
                              <span className="break-all">
                                {binding.last_sync_error}
                              </span>
                            </div>
                          )}
                        </td>
                        <td className="px-3 py-3 text-caption text-foreground">
                          {projectLabel}
                        </td>
                        <td className="px-3 py-3">
                          <span className="inline-flex rounded-full bg-muted px-2 py-0.5 text-caption text-foreground">
                            {syncModeLabel(binding.sync_mode)}
                          </span>
                          {binding.last_synced_at && (
                            <div className="mt-1 text-caption text-muted-foreground">
                              {new Date(binding.last_synced_at).toLocaleString()}
                            </div>
                          )}
                        </td>
                        <td className="px-4 py-3">
                          <div className="flex items-center justify-end gap-1.5">
                            {isManager && (
                              <Button
                                type="button"
                                variant="outline"
                                size="sm"
                                onClick={() =>
                                  setMode({ kind: "edit", binding })
                                }
                              >
                                <Pencil className="mr-1 size-3.5" />
                                {t(($) => $.meego.configure_button)}
                              </Button>
                            )}
                            <Button
                              type="button"
                              variant="outline"
                              size="sm"
                              onClick={() => syncMutation.mutate(binding.id)}
                              disabled={syncing}
                            >
                              <RefreshCw
                                className={
                                  syncing
                                    ? "mr-1 size-3.5 animate-spin motion-reduce:animate-none"
                                    : "mr-1 size-3.5"
                                }
                              />
                              {syncing
                                ? t(($) => $.meego.syncing)
                                : t(($) => $.meego.sync_now)}
                            </Button>
                            <Button
                              type="button"
                              variant="ghost"
                              size="icon-sm"
                              onClick={() =>
                                void handleCopyWebhook(binding.webhook_path)
                              }
                              title={t(($) => $.meego.webhook_title)}
                              aria-label={t(($) => $.meego.webhook_title)}
                            >
                              <Copy className="size-3.5" />
                            </Button>
                            {isManager && (
                              <>
                                <Switch
                                  checked={binding.enabled}
                                  onCheckedChange={(enabled) =>
                                    toggleMutation.mutate({
                                      id: binding.id,
                                      enabled,
                                    })
                                  }
                                  aria-label={t(($) => $.meego.toggle_aria)}
                                />
                                <Button
                                  type="button"
                                  variant="ghost"
                                  size="icon-sm"
                                  onClick={() =>
                                    deleteMutation.mutate(binding.id)
                                  }
                                  aria-label={t(($) => $.meego.delete_aria)}
                                >
                                  <Trash2 className="size-3.5 text-destructive" />
                                </Button>
                              </>
                            )}
                          </div>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </SettingsCard>
      </SettingsSection>

      {/* Member Mapping Table */}
      <SettingsSection
        title={t(($) => $.meego.members_section_title)}
        description={t(($) => $.meego.members_section_description)}
        action={
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => void refetchMembers()}
            disabled={!status?.authenticated || membersLoading}
          >
            <RefreshCw className="mr-1.5 size-3.5" />
            {t(($) => $.meego.members_refresh)}
          </Button>
        }
      >
        <SettingsCard>
          {membersLoading ? (
            <div className="flex items-center justify-center py-6 text-body text-muted-foreground">
              <Loader2 className="mr-2 size-4 animate-spin motion-reduce:animate-none" />
              {t(($) => $.meego.loading)}
            </div>
          ) : memberMappings.length === 0 ? (
            <div className="px-4 py-6 text-body text-muted-foreground">
              {t(($) => $.meego.members_empty)}
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full border-collapse text-left text-body">
                <thead>
                  <tr className="border-b border-surface-border bg-muted/30 text-caption font-medium text-muted-foreground">
                    <th className="px-4 py-2.5">
                      {t(($) => $.meego.members_col_member)}
                    </th>
                    <th className="px-3 py-2.5">
                      {t(($) => $.meego.members_col_user_key)}
                    </th>
                    <th className="px-3 py-2.5">
                      {t(($) => $.meego.members_col_source)}
                    </th>
                    {isManager && (
                      <th className="px-4 py-2.5 text-right">
                        {t(($) => $.meego.table_col_actions)}
                      </th>
                    )}
                  </tr>
                </thead>
                <tbody className="divide-y divide-surface-border">
                  {memberMappings.map((member) => (
                    <MemberMappingRow
                      key={member.user_id}
                      member={member}
                      isManager={isManager}
                      saving={saveMemberMutation.isPending}
                      onSave={(userKey) =>
                        saveMemberMutation.mutate({
                          userId: member.user_id,
                          meegoUserKey: userKey,
                          meegoName: member.meego_name || member.user_name,
                        })
                      }
                    />
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </SettingsCard>
      </SettingsSection>
    </SettingsTab>
  );
}

function MemberMappingRow({
  member,
  isManager,
  saving,
  onSave,
}: {
  member: MeegoMemberMapping;
  isManager: boolean;
  saving: boolean;
  onSave: (userKey: string) => void;
}) {
  const { t } = useT("settings");
  const [editing, setEditing] = useState(false);
  const [draftKey, setDraftKey] = useState(member.meego_user_key);

  const sourceLabel =
    member.source === "auto"
      ? t(($) => $.meego.member_source_auto)
      : member.source === "manual"
        ? t(($) => $.meego.member_source_manual)
        : t(($) => $.meego.member_source_unmapped);

  const handleCommit = () => {
    onSave(draftKey.trim());
    setEditing(false);
  };

  return (
    <tr>
      <td className="px-4 py-2.5">
        <div className="font-medium text-foreground">{member.user_name}</div>
        <div className="text-caption text-muted-foreground">
          {member.user_email}
        </div>
      </td>
      <td className="px-3 py-2.5">
        {editing ? (
          <Input
            className="h-8 max-w-xs font-mono text-caption"
            placeholder={t(($) => $.meego.member_key_placeholder)}
            value={draftKey}
            onChange={(e) => setDraftKey(e.target.value)}
            onKeyDown={(e) => {
              if (isImeComposing(e)) return;
              if (e.key === "Enter") {
                e.preventDefault();
                handleCommit();
              } else if (e.key === "Escape") {
                e.preventDefault();
                setDraftKey(member.meego_user_key);
                setEditing(false);
              }
            }}
          />
        ) : member.meego_user_key ? (
          <div className="font-mono text-caption text-foreground">
            {member.meego_user_key}
            {member.meego_name ? ` · ${member.meego_name}` : ""}
          </div>
        ) : (
          <span className="text-caption text-muted-foreground">—</span>
        )}
      </td>
      <td className="px-3 py-2.5">
        <span className="inline-flex rounded-full bg-muted px-2 py-0.5 text-caption text-muted-foreground">
          {sourceLabel}
        </span>
      </td>
      {isManager && (
        <td className="px-4 py-2.5 text-right">
          {editing ? (
            <div className="flex items-center justify-end gap-1.5">
              <Button
                type="button"
                size="sm"
                onClick={handleCommit}
                disabled={saving}
              >
                {t(($) => $.meego.save)}
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => {
                  setDraftKey(member.meego_user_key);
                  setEditing(false);
                }}
              >
                {t(($) => $.meego.cancel)}
              </Button>
            </div>
          ) : (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => {
                setDraftKey(member.meego_user_key);
                setEditing(true);
              }}
            >
              <Pencil className="mr-1 size-3.5" />
              {t(($) => $.meego.edit_button)}
            </Button>
          )}
        </td>
      )}
    </tr>
  );
}
