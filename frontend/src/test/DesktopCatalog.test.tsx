import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import * as bindings from "../lib/wails";
import { useProviderStore } from "../stores/providerStore";
import { DesktopCatalog, selectFixture } from "./fixtures/desktop/DesktopCatalog";

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  useProviderStore.setState(useProviderStore.getInitialState(), true);
});

it("restores dialog focus and exposes picker states without a provider", async () => {
  vi.spyOn(bindings, "getSettings").mockResolvedValue({});
  selectFixture("Ready");
  await act(async () => { render(<DesktopCatalog />); });
  const launch = screen.getByRole("button", { name: "Open project dialog" });
  launch.focus();
  fireEvent.click(launch);
  expect(screen.getByRole("textbox", { name: "Project name" })).toHaveFocus();
  fireEvent.keyDown(document.activeElement!, { key: "Escape" });
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(launch).toHaveFocus();

  expect(screen.getByText("Active · Connection failed")).toHaveAttribute("data-tone", "error");
  const trigger = () => screen.getByRole("button", { name: /^Model:/ });
  fireEvent.click(trigger());
  expect(screen.getByRole("searchbox")).toHaveFocus();
  expect(screen.getByRole("menuitemradio", { name: /long-model-identifier/ })).toBeVisible();
  fireEvent.keyDown(document, { key: "Escape" });
  expect(trigger()).toHaveFocus();

  const picker = screen.getByLabelText("Picker");
  for (const value of ["Pending", "Error", "Empty", "Disabled"]) {
    await act(async () => { fireEvent.change(picker, { target: { value } }); });
    if (value === "Disabled") {
      expect(trigger()).toBeDisabled();
      continue;
    }
    fireEvent.click(trigger());
    if (value === "Pending") expect(screen.getByRole("status")).toHaveTextContent("Loading models");
    if (value === "Error") expect(screen.getByRole("alert")).toHaveTextContent("Could not refresh");
    if (value === "Empty") expect(screen.getByText(/Developer API key is not configured/)).toBeVisible();
  }
});
