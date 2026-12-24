import { describe, it, expect } from "vitest";
import { render, screen, fireEvent } from "@testing-library/svelte";
import NewUserModal from "./NewUserModal.svelte";
import NewInstanceModal from "./NewInstanceModal.svelte";

describe("NewUserModal", () => {
  it("forgets what was typed, the password included, once it is closed", async () => {
    const { rerender } = render(NewUserModal, { show: true });
    const password = screen.getByLabelText(/password/i);
    await fireEvent.input(password, { target: { value: "s3cret" } });
    expect(password.value).toBe("s3cret");
    await rerender({ show: false });
    await rerender({ show: true });
    expect(screen.getByLabelText(/password/i).value).toBe("");
  });
});

describe("NewInstanceModal", () => {
  it("starts empty again once it was closed", async () => {
    const { rerender } = render(NewInstanceModal, { show: true });
    await fireEvent.input(screen.getByLabelText("Instance Name"), { target: { value: "lab" } });
    await fireEvent.input(screen.getByLabelText("Admin password"), { target: { value: "s3cret" } });
    await fireEvent.click(screen.getByRole("checkbox", { name: "Web access" }));
    await rerender({ show: false });
    await rerender({ show: true });
    expect(screen.getByLabelText("Instance Name").value).toBe("");
    expect(screen.getByLabelText("Admin password").value).toBe("");
    expect(screen.getByRole("checkbox", { name: "Web access" }).checked).toBe(true);
  });
});
