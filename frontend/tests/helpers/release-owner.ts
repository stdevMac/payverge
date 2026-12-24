import { expect, type APIRequestContext } from "@playwright/test";
import {
  seedOwnerLaunchInvite,
  verifyOwnerEmailForJourney,
} from "./owner-onboarding";

const API_BASE =
  process.env.PLAYWRIGHT_API_BASE || "http://localhost:8080/api/v1";
const ORIGIN =
  process.env.PLAYWRIGHT_API_ORIGIN ||
  process.env.PLAYWRIGHT_BASE_URL ||
  "http://localhost:3000";

const wait = (ms: number) =>
  new Promise<void>((resolve) => setTimeout(resolve, ms));

/** POST that waits out one auth rate-limit window. */
async function postAuth(
  api: APIRequestContext,
  path: string,
  data: Record<string, string>,
) {
  const options = { headers: { Origin: ORIGIN }, data };
  const response = await api.post(`${API_BASE}${path}`, options);
  if (response.status() !== 429) return response;
  const body = await response.json().catch(() => ({}));
  const seconds = Math.min(Number(body.retry_after) || 60, 60);
  await wait((seconds + 1) * 1000);
  return api.post(`${API_BASE}${path}`, options);
}

/**
 * Register an owner, complete the email-link step and sign in. A default
 * install registers by invitation only and may withhold the session until the
 * address is verified; the same steps also pass when registration is open.
 */
export async function registerVerifiedOwner(
  api: APIRequestContext,
  owner: { email: string; password: string; name: string },
): Promise<string> {
  const inviteCode = `release-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`;
  seedOwnerLaunchInvite(inviteCode);
  const registration = await postAuth(api, "/auth/register", {
    ...owner,
    invite_code: inviteCode,
  });
  expect(registration.status(), await registration.text()).toBe(201);
  verifyOwnerEmailForJourney(owner.email);
  const login = await postAuth(api, "/auth/login", {
    email: owner.email,
    password: owner.password,
  });
  expect(login.status(), await login.text()).toBe(200);
  const token = String((await login.json()).token ?? "");
  expect(token, "login must issue a session token").toBeTruthy();
  return token;
}

/** Open a new venue around the clock: without hours it takes no guest orders. */
export async function openVenueAllDay(
  api: APIRequestContext,
  businessId: number,
  token: string,
): Promise<void> {
  const response = await api.put(
    `${API_BASE}/inside/businesses/${businessId}/operating-hours`,
    {
      headers: { Authorization: `Bearer ${token}`, Origin: ORIGIN },
      data: Array.from({ length: 7 }, (_, day) => ({
        day_of_week: day,
        open_time: "00:00",
        close_time: "23:59",
        is_closed: false,
      })),
    },
  );
  expect(response.status(), await response.text()).toBe(200);
}
