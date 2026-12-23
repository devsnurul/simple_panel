import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import PanelLayout from "@/app/(panel)/layout";
import UsersPage from "@/app/(panel)/users/page";
import LoginPage from "@/app/login/page";
import { Providers } from "@/components/providers";

const replace = vi.fn();
const router = { replace };
vi.mock("next/navigation", () => ({ useRouter: () => router, usePathname: () => "/" }));

const respond = (status: number, body: unknown) => new Response(JSON.stringify(body), { status });
const account = (role: string, permissions: string[]) => ({ id: 1, name: "Ann", email: "a@example.com", role, active: true, created_at: "2026-01-01T00:00:00Z", permissions });
const show = (ui: ReactNode) => render(<Providers>{ui}</Providers>);
const fetchMock = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>();

beforeEach(() => vi.stubGlobal("fetch", fetchMock));
afterEach(() => { cleanup(); vi.resetAllMocks(); });

test("login shows the server's message, then continues on success", async () => {
  fetchMock.mockResolvedValueOnce(respond(401, { error: { code: "invalid_credentials", message: "The email or password is incorrect." } }));
  show(<LoginPage />);
  await userEvent.type(screen.getByLabelText("Email"), "a@example.com");
  await userEvent.type(screen.getByLabelText("Password"), "secret");
  await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
  expect((await screen.findByRole("alert")).textContent).toBe("The email or password is incorrect.");

  fetchMock.mockResolvedValueOnce(respond(200, { data: account("viewer", []) }));
  await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
  await waitFor(() => expect(replace).toHaveBeenCalledWith("/"));
});

test("navigation shows only what the account may use", async () => {
  fetchMock.mockResolvedValue(respond(200, { data: account("viewer", ["tasks.read"]) }));
  show(<PanelLayout>content</PanelLayout>);
  expect(await screen.findByRole("link", { name: "Tasks" })).toBeTruthy();
  expect(screen.queryByRole("link", { name: "Users & access" })).toBeNull();
});

test("an ended session leads to the login page", async () => {
  fetchMock.mockResolvedValue(respond(401, { error: { code: "unauthenticated", message: "Sign in to continue." } }));
  show(<PanelLayout>content</PanelLayout>);
  await waitFor(() => expect(replace).toHaveBeenCalledWith("/login"));
  expect(screen.queryByText("content")).toBeNull();
});

test("adding a user shows field errors next to the field", async () => {
  fetchMock.mockImplementation(async (url, init) => {
    if (url.endsWith("/auth/me")) return respond(200, { data: account("admin", ["users.read", "users.manage"]) });
    if (init?.method === "POST") return respond(409, { error: { code: "email_taken", message: "Taken.", fields: { email: "This email is already in use." } } });
    return respond(200, { data: [] });
  });
  show(<UsersPage />);
  await userEvent.click(await screen.findByRole("button", { name: "Add user" }));
  // An administrator must not be offered roles the server would refuse.
  expect(screen.getAllByRole("option").map((o) => o.textContent)).toEqual(["Developer", "Operator", "Viewer"]);
  await userEvent.type(screen.getByLabelText("Name"), "Bob");
  await userEvent.type(screen.getByLabelText("Email"), "b@example.com");
  await userEvent.type(screen.getByLabelText("Initial password"), "a long password");
  await userEvent.click(screen.getAllByRole("button", { name: "Add user" }).at(-1)!);
  expect(await screen.findByText("This email is already in use.")).toBeTruthy();
  expect(screen.getByLabelText("Email").getAttribute("aria-invalid")).toBe("true");
});
