"use client";

import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import {
  AlertCircle,
  ExternalLink,
  Loader2,
  RefreshCw,
  Send,
  Upload,
} from "@multica/ui/icons";
import { Button } from "@multica/ui/components/ui/button";
import { Input } from "@multica/ui/components/ui/input";
import { api } from "@multica/core/api";
import { useWorkspaceId } from "@multica/core/hooks";
import { isImeComposing } from "@multica/core/utils";
import { issueKeys } from "@multica/core/issues/queries";
import { meegoKeys } from "@multica/core/meego";
import type { IssueMetadata } from "@multica/core/types";
import { useT } from "../../i18n";
import { openExternal } from "../../platform";

export function MeegoIssueLinkCard({
  issueId,
  metadata,
}: {
  issueId: string;
  metadata?: IssueMetadata;
}) {
  const { t } = useT("issues");
  const wsId = useWorkspaceId();
  const qc = useQueryClient();
  const [showCommentBox, setShowCommentBox] = useState(false);
  const [commentText, setCommentText] = useState("");

  const workItemId =
    typeof metadata?.meego_work_item_id === "string"
      ? metadata.meego_work_item_id
      : "";
  const webUrl =
    typeof metadata?.meego_web_url === "string" ? metadata.meego_web_url : "";
  const statusName =
    typeof metadata?.meego_status_name === "string"
      ? metadata.meego_status_name
      : "";
  const syncError =
    typeof metadata?.meego_sync_error === "string"
      ? metadata.meego_sync_error
      : "";

  const refreshMutation = useMutation({
    mutationFn: () => api.syncIssueFromMeego(issueId),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: issueKeys.detail(wsId, issueId) });
      void qc.invalidateQueries({ queryKey: issueKeys.all(wsId) });
      void qc.invalidateQueries({
        queryKey: meegoKeys.issueLink(wsId, issueId),
      });
      toast.success(t(($) => $.meego.refreshed_toast));
    },
    onError: (err) => {
      toast.error(
        err instanceof Error
          ? err.message
          : t(($) => $.meego.refresh_failed_toast),
      );
    },
  });

  const pushStatusMutation = useMutation({
    mutationFn: () => api.pushIssueStatusToMeego(issueId),
    onSuccess: (res) => {
      void qc.invalidateQueries({ queryKey: issueKeys.detail(wsId, issueId) });
      void qc.invalidateQueries({
        queryKey: meegoKeys.issueLink(wsId, issueId),
      });
      toast.success(
        t(($) => $.meego.pushed_status_toast, {
          status: res.target_status,
        }),
      );
    },
    onError: (err) => {
      toast.error(
        err instanceof Error
          ? err.message
          : t(($) => $.meego.push_status_failed_toast),
      );
    },
  });

  const pushCommentMutation = useMutation({
    mutationFn: (content: string) =>
      api.pushIssueCommentToMeego(issueId, content),
    onSuccess: () => {
      setCommentText("");
      setShowCommentBox(false);
      toast.success(t(($) => $.meego.pushed_comment_toast));
    },
    onError: (err) => {
      toast.error(
        err instanceof Error
          ? err.message
          : t(($) => $.meego.push_comment_failed_toast),
      );
    },
  });

  if (!workItemId) return null;

  const handleSendComment = () => {
    const trimmed = commentText.trim();
    if (!trimmed) return;
    pushCommentMutation.mutate(trimmed);
  };

  return (
    <div className="mb-2 space-y-2 rounded-md border border-border bg-muted/30 p-2.5">
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <div className="text-caption font-medium text-muted-foreground">
            {t(($) => $.meego.label)}
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            {webUrl ? (
              <button
                type="button"
                onClick={() => openExternal(webUrl)}
                className="inline-flex items-center gap-1 truncate text-body font-medium text-foreground underline-offset-4 hover:underline"
              >
                <span>{`#${workItemId}`}</span>
                <ExternalLink className="size-3 shrink-0" />
              </button>
            ) : (
              <span className="text-body font-medium text-foreground">
                {`#${workItemId}`}
              </span>
            )}
            {statusName && (
              <span className="truncate rounded-full bg-muted px-2 py-0.5 text-caption text-muted-foreground">
                {statusName}
              </span>
            )}
          </div>
        </div>
      </div>

      <div className="flex flex-wrap items-center gap-1.5">
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => refreshMutation.mutate()}
          disabled={refreshMutation.isPending}
        >
          <RefreshCw
            className={
              refreshMutation.isPending
                ? "mr-1 size-3 animate-spin motion-reduce:animate-none"
                : "mr-1 size-3"
            }
          />
          {t(($) => $.meego.sync)}
        </Button>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => pushStatusMutation.mutate()}
          disabled={pushStatusMutation.isPending}
          title={t(($) => $.meego.push_status_hint)}
        >
          {pushStatusMutation.isPending ? (
            <Loader2 className="mr-1 size-3 animate-spin motion-reduce:animate-none" />
          ) : (
            <Upload className="mr-1 size-3" />
          )}
          {t(($) => $.meego.push_status)}
        </Button>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          onClick={() => setShowCommentBox((v) => !v)}
        >
          <Send className="mr-1 size-3" />
          {t(($) => $.meego.push_comment)}
        </Button>
      </div>

      {showCommentBox && (
        <div className="flex items-center gap-1.5 pt-1">
          <Input
            className="h-8 text-caption"
            placeholder={t(($) => $.meego.push_comment_placeholder)}
            value={commentText}
            onChange={(e) => setCommentText(e.target.value)}
            onKeyDown={(e) => {
              if (isImeComposing(e)) return;
              if (e.key === "Enter") {
                e.preventDefault();
                handleSendComment();
              } else if (e.key === "Escape") {
                e.preventDefault();
                setShowCommentBox(false);
              }
            }}
          />
          <Button
            type="button"
            size="sm"
            onClick={handleSendComment}
            disabled={!commentText.trim() || pushCommentMutation.isPending}
          >
            {pushCommentMutation.isPending ? (
              <Loader2 className="size-3 animate-spin motion-reduce:animate-none" />
            ) : (
              t(($) => $.meego.send)
            )}
          </Button>
        </div>
      )}

      {syncError && (
        <div className="flex items-start gap-1 text-caption text-destructive">
          <AlertCircle className="mt-0.5 size-3.5 shrink-0" />
          <span className="break-all">{syncError}</span>
        </div>
      )}
    </div>
  );
}
