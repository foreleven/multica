"use client";

import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { AlertCircle, Download, ExternalLink, Loader2 } from "@multica/ui/icons";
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
import { Textarea } from "@multica/ui/components/ui/textarea";
import { api } from "@multica/core/api";
import { useWorkspaceId } from "@multica/core/hooks";
import { issueKeys } from "@multica/core/issues/queries";
import { projectListOptions } from "@multica/core/projects/queries";
import {
  meegoBindingsOptions,
  meegoBindingWorkItemsOptions,
  type ImportMeegoWorkItemsRequest,
} from "@multica/core/meego";
import { useT } from "../../i18n";
import { openExternal } from "../../platform";

type ImportTab = "url" | "browse";

export function MeegoImportDialog({
  open,
  onOpenChange,
  defaultProjectId,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  defaultProjectId?: string;
}) {
  const { t } = useT("issues");
  const wsId = useWorkspaceId();
  const qc = useQueryClient();

  const [tab, setTab] = useState<ImportTab>("url");
  const [urlOrId, setUrlOrId] = useState("");
  const [selectedBindingId, setSelectedBindingId] = useState("");
  const [targetProjectId, setTargetProjectId] = useState(
    defaultProjectId ?? "",
  );
  const [browseQuery, setBrowseQuery] = useState("");
  const [selectedIds, setSelectedIds] = useState<string[]>([]);

  const { data: bindings = [] } = useQuery(meegoBindingsOptions(wsId));
  const { data: projects = [] } = useQuery(projectListOptions(wsId));

  const effectiveBrowseBindingId = selectedBindingId || bindings[0]?.id || "";

  const {
    data: workItems = [],
    isFetching: itemsLoading,
    error: itemsError,
  } = useQuery(
    meegoBindingWorkItemsOptions(
      wsId,
      effectiveBrowseBindingId,
      open && tab === "browse" && Boolean(effectiveBrowseBindingId),
    ),
  );

  const filteredItems = useMemo(() => {
    const q = browseQuery.trim().toLowerCase();
    if (!q) return workItems;
    return workItems.filter(
      (item) =>
        item.name.toLowerCase().includes(q) ||
        item.work_item_id.toLowerCase().includes(q) ||
        item.status_name.toLowerCase().includes(q),
    );
  }, [workItems, browseQuery]);

  const importMutation = useMutation({
    mutationFn: (payload: ImportMeegoWorkItemsRequest) =>
      api.importMeegoWorkItems(payload),
    onSuccess: (res) => {
      void qc.invalidateQueries({ queryKey: issueKeys.all(wsId) });
      toast.success(
        t(($) => $.meego.import_success_toast, {
          synced: res.synced_issues,
          created: res.created_issues,
          updated: res.updated_issues,
        }),
      );
      setUrlOrId("");
      setSelectedIds([]);
      onOpenChange(false);
    },
    onError: (err) => {
      toast.error(
        err instanceof Error
          ? err.message
          : t(($) => $.meego.import_failed_toast),
      );
    },
  });

  const toggleItem = (id: string) => {
    setSelectedIds((prev) =>
      prev.includes(id) ? prev.filter((item) => item !== id) : [...prev, id],
    );
  };

  const handleImport = () => {
    if (tab === "url") {
      if (!urlOrId.trim()) {
        toast.error(t(($) => $.meego.import_input_required));
        return;
      }
      importMutation.mutate({
        binding_id: selectedBindingId || undefined,
        url_or_id: urlOrId.trim(),
        project_id: targetProjectId || null,
      });
      return;
    }

    if (!effectiveBrowseBindingId || selectedIds.length === 0) {
      toast.error(t(($) => $.meego.import_select_required));
      return;
    }
    importMutation.mutate({
      binding_id: effectiveBrowseBindingId,
      work_item_ids: selectedIds,
      project_id: targetProjectId || null,
    });
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t(($) => $.meego.import_dialog_title)}</DialogTitle>
          <DialogDescription>
            {t(($) => $.meego.import_dialog_description)}
          </DialogDescription>
        </DialogHeader>

        <div className="inline-flex w-fit items-center gap-0.5 rounded-lg bg-muted p-0.5">
          <button
            type="button"
            onClick={() => setTab("url")}
            className={
              tab === "url"
                ? "rounded-md bg-background px-3 py-1 text-caption font-medium text-foreground shadow-surface"
                : "rounded-md px-3 py-1 text-caption font-medium text-muted-foreground hover:text-foreground"
            }
          >
            {t(($) => $.meego.import_tab_url)}
          </button>
          <button
            type="button"
            onClick={() => setTab("browse")}
            className={
              tab === "browse"
                ? "rounded-md bg-background px-3 py-1 text-caption font-medium text-foreground shadow-surface"
                : "rounded-md px-3 py-1 text-caption font-medium text-muted-foreground hover:text-foreground"
            }
          >
            {t(($) => $.meego.import_tab_browse)}
          </button>
        </div>

        <div className="min-w-0 space-y-3">
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label htmlFor="meego-import-binding">
                {t(($) => $.meego.import_binding_label)}
              </Label>
              <select
                id="meego-import-binding"
                className="flex h-9 w-full rounded-md border border-border bg-background px-3 text-body text-foreground"
                value={
                  tab === "browse" ? effectiveBrowseBindingId : selectedBindingId
                }
                onChange={(e) => {
                  setSelectedBindingId(e.target.value);
                  setSelectedIds([]);
                }}
              >
                {tab === "url" && (
                  <option value="">
                    {t(($) => $.meego.import_binding_auto)}
                  </option>
                )}
                {bindings.map((b) => (
                  <option key={b.id} value={b.id}>
                    {`${b.meego_space_name || b.meego_simple_name || b.meego_project_key} · ${b.work_item_type_name || b.work_item_type_key}`}
                  </option>
                ))}
              </select>
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="meego-import-project">
                {t(($) => $.meego.import_project_label)}
              </Label>
              <select
                id="meego-import-project"
                className="flex h-9 w-full rounded-md border border-border bg-background px-3 text-body text-foreground"
                value={targetProjectId}
                onChange={(e) => setTargetProjectId(e.target.value)}
              >
                <option value="">
                  {t(($) => $.meego.import_project_default)}
                </option>
                {projects.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.title}
                  </option>
                ))}
              </select>
            </div>
          </div>

          {tab === "url" ? (
            <div className="space-y-1.5">
              <Label htmlFor="meego-import-urls">
                {t(($) => $.meego.import_url_label)}
              </Label>
              <Textarea
                id="meego-import-urls"
                rows={4}
                placeholder={t(($) => $.meego.import_url_placeholder)}
                value={urlOrId}
                onChange={(e) => setUrlOrId(e.target.value)}
              />
            </div>
          ) : (
            <div className="space-y-2">
              <Input
                placeholder={t(($) => $.meego.import_search_placeholder)}
                value={browseQuery}
                onChange={(e) => setBrowseQuery(e.target.value)}
              />
              <div className="max-h-60 divide-y divide-border overflow-y-auto rounded-md border border-border">
                {itemsLoading ? (
                  <div className="flex items-center justify-center py-8 text-body text-muted-foreground">
                    <Loader2 className="mr-2 size-4 animate-spin motion-reduce:animate-none" />
                    {t(($) => $.meego.import_loading_items)}
                  </div>
                ) : itemsError ? (
                  <div className="flex items-start gap-2 p-3 text-caption text-destructive">
                    <AlertCircle className="mt-0.5 size-3.5 shrink-0" />
                    <span className="break-all">
                      {itemsError instanceof Error
                        ? itemsError.message
                        : t(($) => $.meego.import_load_items_failed)}
                    </span>
                  </div>
                ) : filteredItems.length === 0 ? (
                  <div className="py-6 text-center text-caption text-muted-foreground">
                    {t(($) => $.meego.import_no_items)}
                  </div>
                ) : (
                  filteredItems.map((item) => {
                    const checked = selectedIds.includes(item.work_item_id);
                    return (
                      <label
                        key={item.work_item_id}
                        className="flex cursor-pointer items-start gap-2.5 px-3 py-2 hover:bg-muted/40"
                      >
                        <Checkbox
                          className="mt-1"
                          checked={checked}
                          onCheckedChange={() => toggleItem(item.work_item_id)}
                        />
                        <div className="min-w-0 flex-1">
                          <div className="flex items-center gap-1.5">
                            <span className="font-mono text-caption text-muted-foreground">
                              {`#${item.work_item_id}`}
                            </span>
                            <span className="truncate text-body font-medium text-foreground">
                              {item.name}
                            </span>
                          </div>
                          <div className="mt-0.5 flex flex-wrap items-center gap-1.5 text-caption text-muted-foreground">
                            {item.status_name && (
                              <span className="rounded-full bg-muted px-1.5 py-0.5">
                                {item.status_name}
                              </span>
                            )}
                            {item.priority_name && (
                              <span>{item.priority_name}</span>
                            )}
                          </div>
                        </div>
                        {item.web_url && (
                          <button
                            type="button"
                            className="shrink-0 p-1 text-muted-foreground hover:text-foreground"
                            aria-label={t(($) => $.meego.open_external_aria)}
                            onClick={(e) => {
                              e.preventDefault();
                              openExternal(item.web_url);
                            }}
                          >
                            <ExternalLink className="size-3.5" />
                          </button>
                        )}
                      </label>
                    );
                  })
                )}
              </div>
            </div>
          )}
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
            onClick={handleImport}
            disabled={importMutation.isPending}
          >
            {importMutation.isPending ? (
              <Loader2 className="mr-1.5 size-3.5 animate-spin motion-reduce:animate-none" />
            ) : (
              <Download className="mr-1.5 size-3.5" />
            )}
            {tab === "browse" && selectedIds.length > 0
              ? t(($) => $.meego.import_selected_button, {
                  count: selectedIds.length,
                })
              : t(($) => $.meego.import_button)}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
