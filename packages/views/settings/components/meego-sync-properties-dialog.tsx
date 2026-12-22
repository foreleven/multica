"use client";

import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import {
  AlertCircle,
  Check,
  CheckCheck,
  Loader2,
  RefreshCw,
  Search,
} from "@multica/ui/icons";
import { Button } from "@multica/ui/components/ui/button";
import { Checkbox } from "@multica/ui/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@multica/ui/components/ui/dialog";
import { Input } from "@multica/ui/components/ui/input";
import { Label } from "@multica/ui/components/ui/label";
import { api } from "@multica/core/api";
import { useWorkspaceId } from "@multica/core/hooks";
import { issueKeys } from "@multica/core/issues/queries";
import { propertyKeys } from "@multica/core/properties";
import {
  meegoFieldsOptions,
  meegoKeys,
  type MeegoFieldDef,
  type MeegoSpaceBinding,
} from "@multica/core/meego";
import { useT } from "../../i18n";

const BUILTIN_SKIPPED_KEYS = new Set([
  "name",
  "description",
  "priority",
  "sub_stage",
  "work_item_status",
  "role_owners",
  "template",
  "template_type",
  "deleted",
  "aborted",
  "group_type",
  "is_frozen",
  "finish_status",
  "current_status_operator",
  "watchers",
]);

const IGNORED_FIELD_TYPES = new Set([
  "sub_stage",
  "template_type",
  "work_item_status",
  "work_item_template",
  "_work_item_role",
  "owned_project",
  "schedule",
  "signal",
  "multi_signal",
  "formula",
]);

function isSyncableMeegoField(field: MeegoFieldDef): boolean {
  if (!field.field_key || BUILTIN_SKIPPED_KEYS.has(field.field_key)) {
    return false;
  }
  // Ignore fields without an explicit integration alias (对接标识).
  if (!(field.field_alias ?? "").trim()) {
    return false;
  }
  // Ignore formula / calculated fields (value_generate_mode = Calculate, etc.).
  const genMode = (field.value_generate_mode ?? "").trim().toLowerCase();
  if (genMode && genMode !== "default") {
    return false;
  }
  const typeKey = field.field_type_key.trim().toLowerCase();
  if (IGNORED_FIELD_TYPES.has(typeKey) || typeKey.includes("formula")) {
    return false;
  }
  return true;
}

const RECOMMENDED_DOC_PATTERN =
  /wiki|prd|doc|ux|ue|design|tech|test|需求文档|设计稿|技术文档|测试用例/i;

function isRecommendedDocField(field: MeegoFieldDef): boolean {
  const t = field.field_type_key.toLowerCase();
  if (t === "link" || t === "multi_link") return true;
  return RECOMMENDED_DOC_PATTERN.test(`${field.field_key} ${field.field_name}`);
}

function previewMulticaType(field: MeegoFieldDef): string {
  switch (field.field_type_key.toLowerCase()) {
    case "link":
      return "url";
    case "multi_link":
      return "multi_url";
    case "select":
    case "radio":
    case "tree_select":
    case "business":
    case "work_item_related_select":
      return (field.options?.length ?? 0) > 0 ? "select" : "text";
    case "multi_select":
    case "tree_multi_select":
    case "work_item_related_multi_select":
      return (field.options?.length ?? 0) > 0 ? "multi_select" : "multi_text";
    case "date":
      return "date";
    case "bool":
      return "checkbox";
    case "number":
      return "number";
    case "user":
      return "actor";
    case "multi_user":
      return "multi_actor";
    default:
      return "text";
  }
}

export function MeegoSyncPropertiesDialog({
  open,
  onOpenChange,
  bindings,
  initialBindingId,
  onSynced,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  bindings: MeegoSpaceBinding[];
  initialBindingId?: string;
  onSynced?: (updatedBinding: MeegoSpaceBinding) => void;
}) {
  const { t } = useT("settings");
  const wsId = useWorkspaceId();
  const qc = useQueryClient();

  const [selectedBindingId, setSelectedBindingId] = useState(
    initialBindingId ?? "",
  );
  const [searchQuery, setSearchQuery] = useState("");
  const [selectedKeys, setSelectedKeys] = useState<string[]>([]);
  const [resyncExisting, setResyncExisting] = useState(true);

  const activeBinding = useMemo(() => {
    const id = selectedBindingId || initialBindingId || bindings[0]?.id || "";
    return bindings.find((b) => b.id === id) ?? bindings[0] ?? null;
  }, [bindings, initialBindingId, selectedBindingId]);

  const {
    data: rawFields = [],
    isFetching: fieldsLoading,
    error: fieldsError,
  } = useQuery(
    meegoFieldsOptions(
      wsId,
      activeBinding?.meego_project_key ?? "",
      activeBinding?.work_item_type_key ?? "story",
      open && Boolean(activeBinding),
    ),
  );

  const alreadyMappedKeys = useMemo(() => {
    const set = new Set<string>();
    const props = activeBinding?.field_mapping?.properties ?? {};
    for (const [k, v] of Object.entries(props)) {
      if (v) set.add(v);
      if (k) set.add(k);
    }
    return set;
  }, [activeBinding]);

  const sortedFields = useMemo(() => {
    const usable = rawFields.filter(
      (f) => alreadyMappedKeys.has(f.field_key) || isSyncableMeegoField(f),
    );
    return [...usable].sort((a, b) => {
      const aMapped = alreadyMappedKeys.has(a.field_key) ? 0 : 1;
      const bMapped = alreadyMappedKeys.has(b.field_key) ? 0 : 1;
      if (aMapped !== bMapped) return aMapped - bMapped;
      const aRec = isRecommendedDocField(a) ? 0 : 1;
      const bRec = isRecommendedDocField(b) ? 0 : 1;
      if (aRec !== bRec) return aRec - bRec;
      return (a.field_name || a.field_key).localeCompare(
        b.field_name || b.field_key,
      );
    });
  }, [rawFields, alreadyMappedKeys]);

  const filteredFields = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    if (!q) return sortedFields;
    return sortedFields.filter(
      (f) =>
        f.field_name.toLowerCase().includes(q) ||
        f.field_key.toLowerCase().includes(q) ||
        (f.field_alias ?? "").toLowerCase().includes(q) ||
        f.field_type_key.toLowerCase().includes(q),
    );
  }, [sortedFields, searchQuery]);

  const syncMutation = useMutation({
    mutationFn: () => {
      if (!activeBinding) {
        throw new Error(t(($) => $.meego.sync_props_no_binding));
      }
      return api.syncMeegoBindingProperties(activeBinding.id, {
        field_keys: selectedKeys,
        resync_existing: resyncExisting,
      });
    },
    onSuccess: (res) => {
      void qc.invalidateQueries({ queryKey: propertyKeys.all(wsId) });
      void qc.invalidateQueries({ queryKey: meegoKeys.bindings(wsId) });
      void qc.invalidateQueries({ queryKey: issueKeys.all(wsId) });
      toast.success(
        t(($) => $.meego.sync_props_success_toast, {
          created: res.created_properties.length,
          linked: res.linked_properties.length,
          resynced: res.resynced_issues,
        }),
      );
      if (res.skipped.length > 0) {
        const preview = res.skipped.slice(0, 2).join("；");
        toast.info(
          res.skipped.length > 2
            ? t(($) => $.meego.sync_props_skipped_many_toast, {
                count: res.skipped.length,
                preview,
              })
            : t(($) => $.meego.sync_props_skipped_toast, {
                count: res.skipped.length,
                preview,
              }),
        );
      }
      setSelectedKeys([]);
      onSynced?.(res.binding);
      onOpenChange(false);
    },
    onError: (err) => {
      toast.error(
        err instanceof Error
          ? err.message
          : t(($) => $.meego.sync_props_failed_toast),
      );
    },
  });

  const toggleField = (fieldKey: string) => {
    setSelectedKeys((prev) =>
      prev.includes(fieldKey)
        ? prev.filter((k) => k !== fieldKey)
        : [...prev, fieldKey],
    );
  };

  const allFilteredSelected =
    filteredFields.length > 0 &&
    filteredFields.every((f) => selectedKeys.includes(f.field_key));

  const handleToggleSelectAll = () => {
    const filteredKeys = filteredFields.map((f) => f.field_key);
    if (allFilteredSelected) {
      const filteredSet = new Set(filteredKeys);
      setSelectedKeys((prev) => prev.filter((k) => !filteredSet.has(k)));
    } else {
      setSelectedKeys((prev) => Array.from(new Set([...prev, ...filteredKeys])));
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t(($) => $.meego.sync_props_dialog_title)}</DialogTitle>
          <DialogDescription>
            {t(($) => $.meego.sync_props_dialog_description)}
          </DialogDescription>
        </DialogHeader>

        <div className="min-w-0 space-y-3">
          {bindings.length > 1 && (
            <div className="space-y-1.5">
              <Label htmlFor="meego-sync-props-binding">
                {t(($) => $.meego.sync_props_binding_label)}
              </Label>
              <select
                id="meego-sync-props-binding"
                className="flex h-9 w-full rounded-md border border-border bg-background px-3 text-body text-foreground"
                value={activeBinding?.id ?? ""}
                onChange={(e) => {
                  setSelectedBindingId(e.target.value);
                  setSelectedKeys([]);
                }}
              >
                {bindings.map((b) => (
                  <option key={b.id} value={b.id}>
                    {`${b.meego_space_name || b.meego_simple_name || b.meego_project_key} · ${b.work_item_type_name || b.work_item_type_key}`}
                  </option>
                ))}
              </select>
            </div>
          )}

          <div className="flex flex-wrap items-center gap-2">
            <div className="relative min-w-48 flex-1">
              <Search className="pointer-events-none absolute left-3 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
              <Input
                className="h-8 pl-8 text-body"
                placeholder={t(($) => $.meego.sync_props_search_placeholder)}
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
              />
            </div>
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={fieldsLoading || filteredFields.length === 0}
              onClick={handleToggleSelectAll}
            >
              <CheckCheck className="mr-1.5 size-3.5" />
              {allFilteredSelected
                ? t(($) => $.meego.sync_props_clear_all)
                : t(($) => $.meego.sync_props_select_all)}
            </Button>
          </div>

          <div className="max-h-96 divide-y divide-border overflow-y-auto overflow-x-hidden rounded-md border border-border">
            {fieldsLoading ? (
              <div className="flex items-center justify-center py-8 text-body text-muted-foreground">
                <Loader2 className="mr-2 size-4 animate-spin motion-reduce:animate-none" />
                {t(($) => $.meego.sync_props_loading)}
              </div>
            ) : fieldsError ? (
              <div className="flex items-start gap-2 p-3 text-caption text-destructive">
                <AlertCircle className="mt-0.5 size-3.5 shrink-0" />
                <span className="break-all">
                  {fieldsError instanceof Error
                    ? fieldsError.message
                    : t(($) => $.meego.sync_props_load_failed)}
                </span>
              </div>
            ) : filteredFields.length === 0 ? (
              <div className="py-6 text-center text-caption text-muted-foreground">
                {t(($) => $.meego.sync_props_empty)}
              </div>
            ) : (
              filteredFields.map((field) => {
                const checked = selectedKeys.includes(field.field_key);
                const mapped = alreadyMappedKeys.has(field.field_key);
                const multicaType = previewMulticaType(field);
                return (
                  <label
                    key={field.field_key}
                    className="flex cursor-pointer items-center gap-2.5 px-3 py-2 hover:bg-muted/40"
                  >
                    <Checkbox
                      checked={checked}
                      onCheckedChange={() => toggleField(field.field_key)}
                    />
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-1.5">
                        <span className="truncate text-body font-medium text-foreground">
                          {field.field_name || field.field_key}
                        </span>
                        {mapped && (
                          <span className="inline-flex shrink-0 items-center gap-0.5 rounded-full bg-muted px-1.5 py-0.5 text-caption text-muted-foreground">
                            <Check className="size-3" />
                            {t(($) => $.meego.sync_props_mapped_badge)}
                          </span>
                        )}
                      </div>
                      <div className="truncate font-mono text-caption text-muted-foreground">
                        {field.field_alias && field.field_alias !== field.field_key
                          ? `${field.field_alias} (${field.field_key}) · ${field.field_type_key}`
                          : `${field.field_key} · ${field.field_type_key}`}
                      </div>
                    </div>
                    <span className="shrink-0 rounded-full bg-muted px-2 py-0.5 text-caption text-muted-foreground">
                      {multicaType}
                    </span>
                  </label>
                );
              })
            )}
          </div>

          <label className="flex cursor-pointer items-center gap-2 text-caption text-muted-foreground">
            <Checkbox
              checked={resyncExisting}
              onCheckedChange={(v) => setResyncExisting(Boolean(v))}
            />
            <span>{t(($) => $.meego.sync_props_resync_existing)}</span>
          </label>
        </div>

        <DialogFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => onOpenChange(false)}
          >
            {t(($) => $.meego.cancel)}
          </Button>
          <Button
            type="button"
            disabled={selectedKeys.length === 0 || syncMutation.isPending}
            onClick={() => syncMutation.mutate()}
          >
            {syncMutation.isPending ? (
              <Loader2 className="mr-1.5 size-3.5 animate-spin motion-reduce:animate-none" />
            ) : (
              <RefreshCw className="mr-1.5 size-3.5" />
            )}
            {selectedKeys.length > 0
              ? t(($) => $.meego.sync_props_confirm_count, {
                  count: selectedKeys.length,
                })
              : t(($) => $.meego.sync_props_confirm)}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
