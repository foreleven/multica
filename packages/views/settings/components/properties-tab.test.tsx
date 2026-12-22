import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { IssueProperty } from "@multica/core/types";
import { renderWithI18n } from "../../test/i18n";
import { PropertiesTab } from "./properties-tab";

const OPTION_NAMES = ["Web", "Desktop", "Daemon", "CLI", "Mobile", "Server", "Billing", "Docs"];

const component: IssueProperty = {
  id: "prop-1",
  workspace_id: "workspace-1",
  name: "Component",
  type: "multi_select",
  description: "",
  icon: "",
  config: {
    options: OPTION_NAMES.map((name, i) => ({ id: `opt-${i}`, name, color: "#3b82f6" })),
  },
  position: 1,
  archived: false,
  usage_count: 0,
  created_at: "2026-11-15T00:00:00Z",
  updated_at: "2026-11-15T00:00:00Z",
} as IssueProperty;

const prdDoc: IssueProperty = {
  id: "prop-2",
  workspace_id: "workspace-1",
  name: "PRD",
  type: "url",
  description: "",
  icon: "",
  config: {},
  position: 2,
  archived: false,
  usage_count: 3,
  created_at: "2026-11-15T00:00:00Z",
  updated_at: "2026-11-15T00:00:00Z",
} as IssueProperty;

const versionProp: IssueProperty = {
  id: "prop-3",
  workspace_id: "workspace-1",
  name: "Target Version",
  type: "select",
  description: "",
  icon: "",
  config: { options: [] },
  position: 3,
  archived: false,
  usage_count: 1,
  created_at: "2026-11-15T00:00:00Z",
  updated_at: "2026-11-15T00:00:00Z",
} as IssueProperty;

let mockRole: "member" | "admin" = "member";
let mockProperties: IssueProperty[] = [component];
const mockReorderMutateAsync = vi.fn().mockResolvedValue({ properties: [], total: 0 });

vi.mock("@multica/core/hooks", () => ({
  useWorkspaceId: () => "workspace-1",
}));

vi.mock("@multica/core/paths", () => ({
  useCurrentWorkspace: () => ({ id: "workspace-1", name: "Acme" }),
}));

vi.mock("@multica/core/auth", () => ({
  useAuthStore: (select: (s: { user: { id: string } }) => unknown) =>
    select({ user: { id: "user-1" } }),
}));

vi.mock("@multica/core/workspace/queries", () => ({
  memberListOptions: (wsId: string) => ({ queryKey: ["members", wsId] }),
}));

vi.mock("@multica/core/meego", () => ({
  meegoBindingsOptions: (wsId: string) => ({ queryKey: ["meego", wsId] }),
}));

vi.mock("@multica/core/properties", () => ({
  propertyUsageListOptions: (wsId: string) => ({ queryKey: ["properties", wsId, "with-usage"] }),
  useCreateProperty: () => ({ mutate: vi.fn(), isPending: false }),
  useUpdateProperty: () => ({ mutate: vi.fn(), mutateAsync: vi.fn().mockResolvedValue({}), isPending: false }),
  useReorderProperties: () => ({
    mutate: vi.fn(),
    mutateAsync: mockReorderMutateAsync,
    isPending: false,
  }),
}));

vi.mock("@tanstack/react-query", () => ({
  queryOptions: <T,>(options: T) => options,
  useQuery: (options: { queryKey: unknown[] }) => {
    if (options.queryKey[0] === "members") {
      return {
        data: [{ user_id: "user-1", role: mockRole, name: "Ada" }],
        isLoading: false,
      };
    }
    if (options.queryKey[0] === "meego") {
      return { data: [], isLoading: false };
    }
    return { data: mockProperties, isLoading: false };
  },
}));

describe("PropertiesTab", () => {
  beforeEach(() => {
    mockRole = "member";
    mockProperties = [component];
    mockReorderMutateAsync.mockClear();
  });

  afterEach(() => cleanup());

  // The row shows only a few chips; the rest must stay reachable for members,
  // who have no edit menu to open the property.
  it("lets a member open every option from the keyboard", async () => {
    const user = userEvent.setup();
    renderWithI18n(<PropertiesTab />);

    expect(screen.queryByRole("button", { name: "Actions for Component" })).toBeNull();

    const trigger = screen.getByRole("button", { name: "Show all options for Component" });
    trigger.focus();
    await user.keyboard("{Enter}");

    const popup = await screen.findByRole("dialog");
    for (const name of OPTION_NAMES) {
      expect(within(popup).getByText(name)).toBeInTheDocument();
    }
  });

  it("lets an admin move a property to the top or up/down", async () => {
    mockRole = "admin";
    mockProperties = [component, prdDoc, versionProp];
    const user = userEvent.setup();
    renderWithI18n(<PropertiesTab />);

    // Drag handles are shown for active properties when unfiltered.
    expect(screen.getByRole("button", { name: "Reorder Target Version" })).toBeInTheDocument();

    // Move "Target Version" to the top via row actions menu.
    await user.click(screen.getByRole("button", { name: "Actions for Target Version" }));
    await user.click(await screen.findByRole("menuitem", { name: "Move to top" }));

    expect(mockReorderMutateAsync).toHaveBeenCalledWith(["prop-3", "prop-1", "prop-2"]);
  });

  it("keeps Move to top available while filtering by search", async () => {
    mockRole = "admin";
    mockProperties = [component, prdDoc, versionProp];
    const user = userEvent.setup();
    renderWithI18n(<PropertiesTab />);

    await user.type(screen.getByPlaceholderText("Filter by name..."), "Target");
    // Drag handles hide while filtered so indices stay unambiguous.
    expect(screen.queryByRole("button", { name: "Reorder Target Version" })).toBeNull();

    await user.click(screen.getByRole("button", { name: "Actions for Target Version" }));
    await user.click(await screen.findByRole("menuitem", { name: "Move to top" }));

    expect(mockReorderMutateAsync).toHaveBeenCalledWith(["prop-3", "prop-1", "prop-2"]);
  });
});
