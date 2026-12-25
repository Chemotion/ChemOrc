import { test, expect, dialog, toasts } from "./fixtures.js";
import { apiError } from "./mocks.js";

// The Users page: the statistics table with its inactivity filter, the list,
// the profile (edit, unlock, delete) and the new-user dialog.

const USERS = [
  { email: "user1@example.com", abbreviation: "MM", name: "Max Mustermann", days_since_login: 3, used_space: "1.0 GiB", allocated_space: "5.0 GiB" },
  { email: "old@example.com", abbreviation: "OM", name: "Olga Meier", days_since_login: 200, used_space: "n/a", allocated_space: "n/a" },
  { email: "never@example.com", abbreviation: "NV", name: "Nina Vogel", days_since_login: null, used_space: "n/a", allocated_space: "n/a" }
];
const USER_PATH = "/api/instances/testinst/users/user1@example.com";

async function openUsers(app) {
  app.on("GET /api/instances/testinst/users", USERS);
  await app.open("Users");
  await expect(app.page.getByRole("heading", { name: "Statistics" })).toBeVisible();
}
const select = (page) => page.getByRole("button", { name: /user1@example\.com/ }).first();

test("the statistics table shows every user and the inactivity filter narrows it", async ({ app }) => {
  const { page } = app;
  await openUsers(app);
  const stats = page.getByTestId("users-statistics");
  await expect(stats.getByRole("row")).toHaveCount(4);
  await expect(stats.getByText("1.0 GiB")).toBeVisible();
  await stats.getByLabel("inactive days").fill("100");
  await expect(stats.getByRole("row")).toHaveCount(3);
  await expect(stats.getByText("user1@example.com")).toHaveCount(0);
  await expect(stats.getByText("old@example.com")).toBeVisible();
  await expect(stats.getByText("never@example.com")).toBeVisible();
  expect(app.writes()).toEqual([]);
});

test("a stopped instance asks to be started first", async ({ app }) => {
  app.state.instanceStatus = "Exited";
  await app.open();
  await app.page.getByRole("navigation", { name: "Main" }).getByRole("button", { name: "Users", exact: true }).click();
  await expect(app.page.getByText("Instance must be running:")).toBeVisible();
  expect(app.sent("GET", "/api/instances/testinst/users")).toHaveLength(0);
});

test("selecting a user loads the profile; Save Changes sends the edited fields", async ({ app }) => {
  const { page } = app;
  app.on("PUT " + USER_PATH, { message: "User updated successfully" });
  await openUsers(app);
  await select(page).click();
  await expect(page.locator("#edit-firstname")).toHaveValue("Max");
  await expect(page.locator("#edit-role")).toBeDisabled();
  await page.locator("#edit-firstname").fill("Maximilian");
  await page.locator("#edit-lastname").fill("Musterfrau");
  await page.locator("#edit-abbreviation").fill("MX");
  await page.locator("#edit-password").fill("s3cret-pass");
  await page.getByRole("button", { name: "Save Changes" }).click();
  await expect(toasts(page).getByText("User details updated successfully.")).toBeVisible();
  expect(app.sent("PUT", USER_PATH)[0].body).toEqual({ firstname: "Maximilian", lastname: "Musterfrau", abbreviation: "MX", password: "s3cret-pass" });
});

test("an empty password is not sent", async ({ app }) => {
  const { page } = app;
  app.on("PUT " + USER_PATH, { message: "User updated successfully" });
  await openUsers(app);
  await select(page).click();
  await expect(page.locator("#edit-firstname")).toHaveValue("Max");
  await page.getByRole("button", { name: "Save Changes" }).click();
  await expect(toasts(page).getByText("User details updated successfully.")).toBeVisible();
  expect(app.sent("PUT", USER_PATH)[0].body).toEqual({ firstname: "Max", lastname: "Mustermann", abbreviation: "MM" });
});

test("a refused update shows the error and the form keeps what was typed", async ({ app }) => {
  const { page } = app;
  app.on("PUT " + USER_PATH, apiError(400, "abbreviation is too long"));
  await openUsers(app);
  await select(page).click();
  await page.locator("#edit-abbreviation").fill("TOOLONG");
  await page.getByRole("button", { name: "Save Changes" }).click();
  await expect(toasts(page).getByText("abbreviation is too long")).toBeVisible();
  await expect(page.locator("#edit-abbreviation")).toHaveValue("TOOLONG");
  await expect(page.getByRole("button", { name: "Save Changes" })).toBeEnabled();
});

test("Unlock sends POST .../unlock", async ({ app }) => {
  const { page } = app;
  await openUsers(app);
  await select(page).click();
  await page.getByRole("button", { name: "Unlock" }).click();
  await expect(toasts(page).getByText("User account unlocked successfully.")).toBeVisible();
  expect(app.sent("POST", USER_PATH + "/unlock")).toHaveLength(1);
});

test("a failed unlock shows the error", async ({ app }) => {
  const { page } = app;
  app.on("POST " + USER_PATH + "/unlock", apiError(404, "No user with address user1@example.com was found in instance testinst."));
  await openUsers(app);
  await select(page).click();
  await page.getByRole("button", { name: "Unlock" }).click();
  await expect(toasts(page).getByText("No user with address user1@example.com was found")).toBeVisible();
});

test("Delete asks first: Cancel sends nothing, Delete User sends DELETE", async ({ app }) => {
  const { page } = app;
  await openUsers(app);
  await select(page).click();
  await page.getByRole("button", { name: "Delete", exact: true }).click();
  const confirm = dialog(page, "Confirm Delete");
  await expect(confirm.getByText("user1@example.com")).toBeVisible();
  await confirm.getByRole("button", { name: "Cancel" }).click();
  await expect(confirm).toHaveCount(0);
  expect(app.writes()).toEqual([]);
  await page.getByRole("button", { name: "Delete", exact: true }).click();
  await confirm.getByRole("button", { name: "Delete User" }).click();
  await expect(toasts(page).getByText("User user1@example.com deleted successfully.")).toBeVisible();
  expect(app.sent("DELETE", USER_PATH)).toHaveLength(1);
  await expect(page.getByRole("heading", { name: "User Profile" })).toHaveCount(0);
});

test("Reset 2FA asks first: Cancel sends nothing, the second button sends POST .../reset-2fa", async ({ app }) => {
  const { page } = app;
  app.on("POST " + USER_PATH + "/reset-2fa", { message: "Two-factor sign-in of user1@example.com is off." });
  await openUsers(app);
  await select(page).click();
  await page.getByRole("button", { name: "Reset 2FA" }).click();
  const confirm = dialog(page, "Reset two-factor sign-in");
  await expect(confirm.getByText("user1@example.com")).toBeVisible();
  await confirm.getByRole("button", { name: "Cancel" }).click();
  await expect(confirm).toHaveCount(0);
  expect(app.writes()).toEqual([]);
  await page.getByRole("button", { name: "Reset 2FA" }).click();
  await confirm.getByRole("button", { name: "Reset two-factor sign-in" }).click();
  await expect(toasts(page).getByText("Two-factor sign-in of user1@example.com is off.")).toBeVisible();
  expect(app.sent("POST", USER_PATH + "/reset-2fa")).toHaveLength(1);
  await expect(confirm).toHaveCount(0);
});

test("a failed delete shows the error and the profile stays", async ({ app }) => {
  const { page } = app;
  app.on("DELETE " + USER_PATH, apiError(500, "rails runner failed"));
  await openUsers(app);
  await select(page).click();
  await page.getByRole("button", { name: "Delete", exact: true }).click();
  await dialog(page, "Confirm Delete").getByRole("button", { name: "Delete User" }).click();
  await expect(toasts(page).getByText("rails runner failed")).toBeVisible();
  await expect(page.getByRole("heading", { name: "User Profile" })).toBeVisible();
});

test("+ Create User sends the new user and the list is read again", async ({ app }) => {
  const { page } = app;
  app.on("POST /api/instances/testinst/users", { message: "User created successfully" });
  await openUsers(app);
  const before = app.sent("GET", "/api/instances/testinst/users").length;
  await page.getByRole("button", { name: "+ Create User" }).click();
  const modal = dialog(page, /Create|New/);
  await modal.getByLabel("Email Address").fill("new@example.com");
  await modal.getByLabel("First Name").fill("Nina");
  await modal.getByLabel("Last Name").fill("New");
  await modal.getByLabel("Abbreviation").fill("NN");
  await modal.getByLabel("Account Type").selectOption("Admin");
  await modal.getByLabel("Password").fill("pw-123456");
  await modal.getByRole("button", { name: "Create Account" }).click();
  await expect(toasts(page).getByText('User "new@example.com" created successfully.')).toBeVisible();
  expect(app.sent("POST", "/api/instances/testinst/users")[0].body).toEqual({
    email: "new@example.com", firstname: "Nina", lastname: "New", abbreviation: "NN", type: "Admin", password: "pw-123456"
  });
  await expect.poll(() => app.sent("GET", "/api/instances/testinst/users").length).toBeGreaterThan(before);
});

test("the new-user dialog closes with its × and with Cancel without a request", async ({ app }) => {
  const { page } = app;
  await openUsers(app);
  await page.getByRole("button", { name: "+ Create User" }).click();
  const modal = dialog(page, /Create|New/);
  await modal.getByRole("button", { name: "Close dialog" }).click();
  await expect(modal).toHaveCount(0);
  await page.getByRole("button", { name: "+ Create User" }).click();
  await modal.getByRole("button", { name: "Cancel" }).click();
  await expect(modal).toHaveCount(0);
  expect(app.writes()).toEqual([]);
});

test("a refused creation shows the error", async ({ app }) => {
  const { page } = app;
  app.on("POST /api/instances/testinst/users", apiError(400, "A user with email new@example.com already exists in instance testinst."));
  await openUsers(app);
  await page.getByRole("button", { name: "+ Create User" }).click();
  const modal = dialog(page, /Create|New/);
  await modal.getByLabel("Email Address").fill("new@example.com");
  await modal.getByLabel("First Name").fill("N");
  await modal.getByLabel("Last Name").fill("N");
  await modal.getByLabel("Abbreviation").fill("N");
  await modal.getByLabel("Password").fill("pw-123456");
  await modal.getByRole("button", { name: "Create Account" }).click();
  await expect(toasts(page).getByText("already exists in instance testinst")).toBeVisible();
  // what was typed stays for another try
  await expect(modal.getByLabel("Email Address")).toHaveValue("new@example.com");
  await expect(modal.getByLabel("Password")).toHaveValue("pw-123456");
});

test("a list that cannot be read says so and Try again reads it", async ({ app }) => {
  const { page } = app;
  let fail = true;
  app.on("GET /api/instances/testinst/users", () => (fail ? apiError(500, "rails runner timed out") : USERS));
  await app.open("Users");
  await expect(page.getByText("The users could not be loaded.").first()).toBeVisible();
  fail = false;
  await page.getByTestId("users-statistics").getByRole("button", { name: "Try again" }).click();
  await expect(page.getByTestId("users-statistics").getByText("old@example.com")).toBeVisible();
});

test("the list shows each abbreviation beside the address", async ({ app }) => {
  const { page } = app;
  await openUsers(app);
  const list = page.locator(".user-list");
  await expect(list.getByRole("button", { name: /user1@example\.com\s+MM/ })).toBeVisible();
  await expect(list.getByRole("button", { name: /old@example\.com\s+OM/ })).toBeVisible();
});

test("the search field finds by name, address or abbreviation, in any case", async ({ app }) => {
  const { page } = app;
  await openUsers(app);
  const list = page.locator(".user-list");
  const search = page.getByLabel("Find by name, email or abbreviation");
  await expect(list.getByRole("button")).toHaveCount(3);
  await search.fill("meier");
  await expect(list.getByRole("button")).toHaveCount(1);
  await expect(list.getByText("old@example.com")).toBeVisible();
  await search.fill("NV");
  await expect(list.getByText("never@example.com")).toBeVisible();
  await expect(list.getByRole("button")).toHaveCount(1);
  await search.fill("USER1@");
  await expect(list.getByText("user1@example.com")).toBeVisible();
  await search.fill("nobody");
  await expect(list.getByRole("button")).toHaveCount(0);
  await expect(page.getByText("No user matches.")).toBeVisible();
  await search.fill("");
  await expect(list.getByRole("button")).toHaveCount(3);
  expect(app.writes()).toEqual([]);
});

test("the delete question names the user by address, name and abbreviation", async ({ app }) => {
  const { page } = app;
  await openUsers(app);
  await select(page).click();
  await page.getByRole("button", { name: "Delete", exact: true }).click();
  const confirm = dialog(page, "Confirm Delete");
  await expect(confirm.getByText("user1@example.com")).toBeVisible();
  await expect(confirm).toContainText("Max Mustermann, abbreviation MM");
});

const ADMIN_PATH = "/api/instances/testinst/users/eln-admin@kit.edu";
const WITH_DEFAULT_ADMIN = [{ email: "eln-admin@kit.edu", abbreviation: "ADM", name: "ELN Admin", days_since_login: null, used_space: "n/a", allocated_space: "n/a", defaultAdmin: true }, ...USERS];

test("the default admin account gets a card that changes it with the user update request and then goes away", async ({ app }) => {
  const { page } = app;
  let secured = false;
  app.on("GET /api/instances/testinst/users", () => (secured ? [{ ...WITH_DEFAULT_ADMIN[0], email: "sam@example.org", defaultAdmin: false }, ...USERS] : WITH_DEFAULT_ADMIN));
  app.on("PUT " + ADMIN_PATH, () => {
    secured = true;
    return { message: "User updated successfully" };
  });
  await app.open("Users");
  const card = page.getByTestId("secure-admin");
  await expect(card.getByRole("heading", { name: "Secure the admin account" })).toBeVisible();
  await expect(card.getByRole("button", { name: "About Secure the admin account" })).toBeVisible();
  const go = card.getByRole("button", { name: "Secure the account" });
  await expect(go).toBeDisabled();
  await card.getByLabel("E-mail address").fill("sam@example.org");
  await card.getByLabel("First name").fill("Sam");
  await card.getByLabel("Last name").fill("Harper");
  await expect(go).toBeDisabled();
  // the abbreviation is not asked for: the account keeps the ELN's own
  await expect(card.getByLabel("Abbreviation")).toHaveCount(0);
  await card.getByLabel("New password").fill("a-new-long-password");
  await go.click();
  await expect(toasts(page).getByText("The admin account is secured")).toBeVisible();
  expect(app.sent("PUT", ADMIN_PATH)[0].body).toEqual({ newEmail: "sam@example.org", firstname: "Sam", lastname: "Harper", password: "a-new-long-password" });
  await expect(page.getByTestId("secure-admin")).toHaveCount(0);
});

test("a refused change of the default admin shows the error and keeps the card", async ({ app }) => {
  const { page } = app;
  app.on("GET /api/instances/testinst/users", WITH_DEFAULT_ADMIN);
  app.on("PUT " + ADMIN_PATH, apiError(400, "password is invalid: too short"));
  await app.open("Users");
  const card = page.getByTestId("secure-admin");
  await card.getByLabel("E-mail address").fill("sam@example.org");
  await card.getByLabel("First name").fill("Sam");
  await card.getByLabel("Last name").fill("Harper");
  await card.getByLabel("New password").fill("short");
  await card.getByRole("button", { name: "Secure the account" }).click();
  await expect(toasts(page).getByText("password is invalid: too short")).toBeVisible();
  await expect(card).toBeVisible();
  await expect(card.getByLabel("New password")).toHaveValue("");
});

test("no card once the admin account has its own abbreviation", async ({ app }) => {
  const { page } = app;
  app.on("GET /api/instances/testinst/users", [{ ...WITH_DEFAULT_ADMIN[0], abbreviation: "SH", defaultAdmin: false }, ...USERS]);
  await app.open("Users");
  await expect(page.getByRole("heading", { name: "Statistics" })).toBeVisible();
  await expect(page.getByTestId("users-statistics").getByText("eln-admin@kit.edu")).toBeVisible();
  await expect(page.getByTestId("secure-admin")).toHaveCount(0);
});
