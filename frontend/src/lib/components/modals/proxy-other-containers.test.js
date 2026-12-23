// The word typed to stop or remove a proxy other containers use is asked
// afresh every time the dialog opens: typed once for Stop, it must not leave
// Remove already confirmed.
import { render, screen, fireEvent } from "@testing-library/svelte";
import { describe, it, expect, vi } from "vitest";
import ProxyOtherContainersModal from "./ProxyOtherContainersModal.svelte";

describe("ProxyOtherContainersModal", () => {
  it("asks for the word again for the next action", async () => {
    const onConfirm = vi.fn();
    const onCancel = vi.fn();
    const { rerender } = render(ProxyOtherContainersModal, { pending: { action: "stop", names: ["web"] }, onConfirm, onCancel });
    await fireEvent.input(screen.getByLabelText(/Type/), { target: { value: "traefik" } });
    expect(screen.getByRole("button", { name: "Stop Proxy" })).toBeEnabled();
    await fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await rerender({ pending: null, onConfirm, onCancel });
    await rerender({ pending: { action: "remove", names: ["web"] }, onConfirm, onCancel });
    expect(screen.getByLabelText(/Type/)).toHaveValue("");
    expect(screen.getByRole("button", { name: "Remove Proxy" })).toBeDisabled();
  });
});
