import { fireEvent, render, screen, waitFor } from "@testing-library/svelte";
import { beforeEach, describe, expect, it, vi } from "vitest";
import WelcomeMessageModal from "./WelcomeMessageModal.svelte";
import { asking } from "../../state/ask.svelte.js";

const answer = (body, status = 200) => Promise.resolve(new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } }));
const URL_ = "/api/instances/alpha/configs/file?filename=welcome-message.md";

describe("the welcome message", () => {
  let props;
  beforeEach(() => {
    props = { show: true, instanceName: "alpha", file: { exists: true, note: "Seen by everyone." }, onclose: vi.fn(), onhold: vi.fn(), onsaved: vi.fn() };
    globalThis.fetch = vi.fn((url, init) => (init?.method ? answer({ message: "ok" }) : answer({ content: "# Hello" })));
  });

  it("shows the text with its preview, and saves a change", async () => {
    render(WelcomeMessageModal, { props });
    const field = await screen.findByLabelText("Text (Markdown)");
    expect(field.value).toBe("# Hello");
    expect(screen.getByRole("heading", { name: "Hello", level: 1 })).toBeInTheDocument();
    expect(screen.getByText("Seen by everyone.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();

    await fireEvent.input(field, { target: { value: "**Hi**" } });
    expect(screen.getByText("Hi").tagName).toBe("STRONG");
    expect(props.onhold).toHaveBeenLastCalledWith(true); // Escape doesn't lose it
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(props.onclose).toHaveBeenCalled());
    const [url, init] = fetch.mock.calls.at(-1);
    expect([url, init.method, JSON.parse(init.body)]).toEqual([URL_, "POST", { content: "**Hi**" }]);
    expect(props.onsaved).toHaveBeenCalledWith("The welcome message is saved.");
  });

  it("keeps the text when saving fails", async () => {
    globalThis.fetch = vi.fn((url, init) => (init?.method ? answer({ error: "disk full" }, 500) : answer({ content: "" })));
    render(WelcomeMessageModal, { props });
    const field = await screen.findByLabelText("Text (Markdown)");
    await fireEvent.input(field, { target: { value: "Hi" } });
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("disk full");
    expect(field.value).toBe("Hi");
    expect(props.onclose).not.toHaveBeenCalled();
  });

  it("offers no empty text to be saved, and removes after a question", async () => {
    render(WelcomeMessageModal, { props });
    const field = await screen.findByLabelText("Text (Markdown)");
    await fireEvent.input(field, { target: { value: " " } });
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    await fireEvent.click(screen.getByRole("button", { name: "Remove" }));
    await waitFor(() => expect(asking.current).not.toBeNull());
    expect(fetch).toHaveBeenCalledTimes(1);
    asking.current.answer(true);
    await waitFor(() => expect(props.onsaved).toHaveBeenCalledWith("The welcome message is removed."));
    expect(fetch.mock.calls.at(-1)[1].method).toBe("DELETE");
  });

  it("says when the text can't be read, and offers nothing to save over it", async () => {
    globalThis.fetch = vi.fn(() => answer({ error: "no Docker" }, 500));
    render(WelcomeMessageModal, { props });
    expect(await screen.findByText(/no Docker/)).toBeInTheDocument();
    expect(screen.queryByLabelText("Text (Markdown)")).toBeNull();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
  });
});
