import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import PanelLayout from "@/app/(panel)/layout";
import AIPage from "@/app/(panel)/ai/page";
import ServersPage from "@/app/(panel)/servers/page";
import UsersPage from "@/app/(panel)/users/page";
import ConnectPage from "@/app/connect/page";
import LoginPage from "@/app/login/page";
import { MetricChart } from "@/components/metric-chart";
import { deviceName } from "@/components/sessions";
import { TwoFactor } from "@/components/two-factor";
import { Providers } from "@/components/providers";

const replace = vi.fn();
const router = { replace };
let search = new URLSearchParams();
vi.mock("next/navigation", () => ({ useRouter: () => router, usePathname: () => "/", useSearchParams: () => search }));

const respond = (status: number, body: unknown) => new Response(JSON.stringify(body), { status });
const account = (role: string, permissions: string[]) => ({ id: 1, name: "Ann", email: "a@example.com", role, active: true, two_factor: false, created_at: "2026-01-01T00:00:00Z", permissions });
const show = (ui: ReactNode) => render(<Providers>{ui}</Providers>);
const fetchMock = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>();

beforeEach(() => vi.stubGlobal("fetch", fetchMock));
afterEach(() => { cleanup(); vi.resetAllMocks(); window.history.replaceState(null, "", "/"); });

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

test("login asks for a two-factor code and sends it with the password", async () => {
  fetchMock.mockResolvedValueOnce(respond(401, { error: { code: "two_factor_required", message: "Enter the code." } }));
  show(<LoginPage />);
  await userEvent.type(screen.getByLabelText("Email"), "a@example.com");
  await userEvent.type(screen.getByLabelText("Password"), "secret");
  await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
  await userEvent.type(await screen.findByLabelText("Two-factor code"), "111111");
  expect(screen.queryByRole("alert")).toBeNull();
  fetchMock.mockResolvedValueOnce(respond(422, { error: { code: "invalid_input", message: "Check.", fields: { code: "This code is not valid." } } }));
  await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
  expect(await screen.findByText("This code is not valid.")).toBeTruthy();
  expect(JSON.parse(String(fetchMock.mock.lastCall![1]!.body))).toEqual({ email: "a@example.com", password: "secret", code: "111111" });
});

test("recovery codes stay open until the user has saved them", async () => {
  fetchMock.mockImplementation(async (url) =>
    respond(200, { data: url.endsWith("/confirm") ? { recovery_codes: ["AAAA-BBBB"] } : { secret: "KEY", uri: "otpauth://totp/x?secret=KEY" } }));
  show(<TwoFactor enabled={false} />);
  await userEvent.click(screen.getByRole("button", { name: "Set up two-factor sign-in" }));
  await userEvent.type(screen.getByLabelText("Current password"), "secret");
  await userEvent.click(screen.getByRole("button", { name: "Continue" }));
  expect(await screen.findByText("KEY")).toBeTruthy();
  await userEvent.type(screen.getByLabelText("Code"), "123456");
  await userEvent.click(screen.getByRole("button", { name: "Turn on" }));
  expect(await screen.findByText("AAAA-BBBB")).toBeTruthy();
  const done = screen.getByRole("button", { name: "Done" }) as HTMLButtonElement;
  expect(done.disabled).toBe(true);
  await userEvent.click(screen.getByLabelText("I have saved these codes"));
  await userEvent.click(done);
  expect(screen.queryByText("AAAA-BBBB")).toBeNull();
});

test("devices get readable names", () => {
  expect(deviceName("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36 Edg/140.0")).toBe("Edge on Windows");
  expect(deviceName("Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1")).toBe("Safari on iPhone");
  expect(deviceName("curl/8")).toBe("Unknown device");
});

test("login returns to the consent page but nowhere else", async () => {
  for (const [next, target] of [["/connect?client_id=x", "/connect?client_id=x"], ["https://evil.example", "/"], ["//evil.example/connect?", "/"]] as const) {
    window.history.replaceState(null, "", `/login?next=${encodeURIComponent(next)}`);
    fetchMock.mockResolvedValueOnce(respond(200, { data: account("viewer", []) }));
    show(<LoginPage />);
    await userEvent.type(screen.getByLabelText("Email"), "a@example.com");
    await userEvent.type(screen.getByLabelText("Password"), "secret");
    await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
    await waitFor(() => expect(replace).toHaveBeenLastCalledWith(target));
    cleanup();
  }
});

test("connecting an AI client names the risk and sends the chosen servers", async () => {
  search = new URLSearchParams("client_id=c1&state=s"); // the address bar may still show the previous page
  const assign = vi.spyOn(window.location, "assign").mockImplementation(() => {});
  fetchMock.mockImplementation(async (url) => {
    if (url.endsWith("/auth/me")) return respond(200, { data: account("viewer", ["servers.read", "ai.connect"]) });
    if (url.endsWith("/check")) return respond(200, { data: { client_name: "Helper", verified_host: "", redirect_host: "localhost:4000", local: true, tools: [] } });
    if (url.endsWith("/ai/authorization")) return respond(200, { data: { redirect_url: "http://localhost:4000/?code=x" } });
    return respond(200, { data: [{ id: 7, name: "web-1" }, { id: 8, name: "web-2" }] });
  });
  show(<ConnectPage />);
  expect(await screen.findByText(/Not verified/)).toBeTruthy();
  expect(screen.getByText(/a program on this computer/)).toBeTruthy();
  const connect = screen.getByRole("button", { name: "Connect" }) as HTMLButtonElement;
  await userEvent.click(screen.getByLabelText("Only these"));
  expect(connect.disabled).toBe(true);
  await userEvent.click(await screen.findByLabelText("web-2"));
  await userEvent.click(connect);
  await waitFor(() => expect(assign).toHaveBeenCalledWith("http://localhost:4000/?code=x"));
  const sent = JSON.parse(String(fetchMock.mock.calls.find(([url]) => url.endsWith("/ai/authorization"))![1]!.body));
  expect(sent).toMatchObject({ approve: true, server_ids: [8], request: { client_id: "c1", state: "s" } });
});

test("only managers can change AI access", async () => {
  const tool = { name: "server_list", title: "List servers", description: "List.", enabled: true };
  const permissions = ["ai.connect"];
  fetchMock.mockImplementation(async (url) => {
    if (url.endsWith("/auth/me")) return respond(200, { data: account("viewer", permissions) });
    if (url.endsWith("/ai")) return respond(200, { data: { configured: true, enabled: true, endpoint: "https://p.example/mcp", tools: [tool] } });
    return respond(200, { data: [] });
  });
  show(<AIPage />);
  expect(await screen.findByText("https://p.example/mcp")).toBeTruthy();
  expect(screen.queryByRole("button", { name: /Turn off|Block/ })).toBeNull();
  cleanup();
  permissions.push("ai.manage");
  show(<AIPage />);
  expect(await screen.findByRole("button", { name: "Turn off AI access" })).toBeTruthy();
  expect(screen.getByRole("button", { name: "Block List servers" })).toBeTruthy();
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

test.each([
  ["", /enroll -url .* -token SECRET/],
  ["https://example.com/install.sh", /^curl -fsSL https:\/\/example\.com\/install\.sh \| sudo bash -s -- agent --url \S+ --token SECRET$/],
])("adding a server shows its commands and reports when it connects (installer %j)", async (installer_url, commands) => {
  const server = { id: 7, name: "web-1", status: "pending", system: null, agent_version: "", capabilities: [], metrics: null, last_seen_at: null, created_at: "2026-01-01T00:00:00Z" };
  fetchMock.mockImplementation(async (url, init) => {
    if (url.endsWith("/auth/me")) return respond(200, { data: account("owner", ["servers.read", "servers.manage"]) });
    if (init?.method === "POST") return respond(201, { data: { server, token: "SECRET", expires_at: "2026-01-01T00:15:00Z", installer_url } });
    if (url.endsWith("/servers/7")) return respond(200, { data: { ...server, status: "healthy" } });
    return respond(200, { data: [] });
  });
  show(<ServersPage />);
  await userEvent.click(await screen.findByRole("button", { name: "Add server" }));
  await userEvent.type(screen.getByLabelText("Name"), "web-1");
  await userEvent.click(screen.getByRole("button", { name: "Continue" }));
  expect(await screen.findByText(commands)).toBeTruthy();
  expect(await screen.findByText("The server is connected.")).toBeTruthy();
});

test("a chart leaves a gap where readings are missing", () => {
  const samples = [0, 1, 2, 8, 9].map((time) => ({ time, value: 50 }));
  const { container } = render(<MetricChart title="CPU use" samples={samples} from={0} to={10} gap={2.5} />);
  expect(container.querySelector("path")?.getAttribute("d")?.match(/M/g)).toHaveLength(2);
  expect(screen.getByRole("img").getAttribute("aria-label")).toContain("latest 50.0 percent");
});
