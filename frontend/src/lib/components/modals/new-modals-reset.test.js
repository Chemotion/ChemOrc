import { describe, it, expect } from "vitest";
import { render, screen, fireEvent } from "@testing-library/svelte";
import NewUserModal from "./NewUserModal.svelte";

describe("NewUserModal", () => {
  it("forgets what was typed, the password included, once it is closed", async () => {
    const { component, rerender } = render(NewUserModal, { show: true });
    const password = screen.getByLabelText(/password/i);
    await fireEvent.input(password, { target: { value: "s3cret" } });
    expect(password.value).toBe("s3cret");
    await rerender({ show: false });
    await rerender({ show: true });
    expect(screen.getByLabelText(/password/i).value).toBe("");
  });
});
