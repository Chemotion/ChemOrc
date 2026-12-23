import "@testing-library/jest-dom";
import { render, screen, fireEvent, waitFor } from "@testing-library/svelte";
import { describe, it, expect, vi, afterEach } from "vitest";
import RootfulDockerNotice from "./RootfulDockerNotice.svelte";

const GUIDE = "https://docs.docker.com/engine/security/rootless/";

function answer(initial) {
  let state = initial;
  const calls = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url, init) => {
      calls.push({ url, init });
      if (init?.method === "POST") state = { ...state, accepted: JSON.parse(init.body).accepted };
      return { ok: true, json: async () => state };
    }),
  );
  return calls;
}

describe("the warning of a Docker that runs as root", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("shows nothing for a rootless engine or Docker Desktop", async () => {
    const calls = answer({ rootful: false, accepted: false });
    render(RootfulDockerNotice);
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(screen.queryByTestId("rootful-docker")).toBeNull();
  });

  it("warns, with the link, where the risk is accepted", async () => {
    answer({ rootful: true, accepted: true, warning: "Docker runs as root here, as you accepted.", risk: "the risk", guideUrl: GUIDE });
    render(RootfulDockerNotice);
    expect(await screen.findByText(/as you accepted/)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /rootless guide/ })).toHaveAttribute("href", GUIDE);
    expect(screen.getByRole("checkbox", { name: "I understand the risk" })).toBeChecked();
  });

  it("the box accepts the risk, and takes it back", async () => {
    const calls = answer({ rootful: true, accepted: false, warning: "", risk: "Docker runs as root on this machine.", guideUrl: GUIDE });
    render(RootfulDockerNotice);
    const box = await screen.findByRole("checkbox", { name: "I understand the risk" });
    expect(screen.getByText("Docker runs as root on this machine.")).toBeInTheDocument();
    expect(box).not.toBeChecked();
    await fireEvent.click(box);
    await waitFor(() => expect(box).toBeChecked());
    const post = calls.find((c) => c.init?.method === "POST");
    expect(post.url).toBe("/api/system/rootful-docker");
    expect(JSON.parse(post.init.body)).toEqual({ accepted: true });
    await fireEvent.click(box);
    await waitFor(() => expect(box).not.toBeChecked());
  });
});
