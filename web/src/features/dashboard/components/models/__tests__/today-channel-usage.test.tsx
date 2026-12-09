/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import {
  focusManager,
  QueryClient,
  QueryClientProvider,
} from "@tanstack/react-query";
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
} from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/lib/api";

import { TodayChannelUsage } from "../today-channel-usage";

let client: QueryClient;
let requests: number;

beforeEach(() => {
  vi.useFakeTimers();
  focusManager.setFocused(true);
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  requests = 0;
  vi.spyOn(api, "get").mockImplementation(async () => {
    requests++;
    return {
      data: {
        success: true,
        data: {
          date: "2026-12-09",
          start_timestamp: 1796745600,
          updated_at: 1796792400,
          total_count: requests,
          total_quota: 0,
          total_token_used: 0,
          channels: [],
        },
      },
    };
  });
});

afterEach(() => {
  cleanup();
  client.clear();
  focusManager.setFocused(undefined);
  vi.useRealTimers();
});

async function renderUsage() {
  render(
    <QueryClientProvider client={client}>
      <TodayChannelUsage />
    </QueryClientProvider>,
  );
  await act(() => vi.advanceTimersByTimeAsync(1));
  expect(screen.getByRole("button", { name: "Refresh now" })).toBeEnabled();
}

describe("today channel consumption refresh", () => {
  it("refreshes every two minutes while the page is visible", async () => {
    await renderUsage();
    expect(requests).toBe(1);
    await act(() => vi.advanceTimersByTimeAsync(119_000));
    expect(requests).toBe(1);
    await act(() => vi.advanceTimersByTimeAsync(1_001));
    expect(requests).toBe(2);
  });

  it("pauses polling in the background and refreshes stale data on return", async () => {
    await renderUsage();
    act(() => focusManager.setFocused(false));
    await act(() => vi.advanceTimersByTimeAsync(240_000));
    expect(requests).toBe(1);
    await act(async () => {
      focusManager.setFocused(true);
      await vi.advanceTimersByTimeAsync(1);
    });
    expect(requests).toBe(2);
  });

  it("shares fresh data on remount and allows a manual refresh", async () => {
    await renderUsage();
    cleanup();
    await renderUsage();
    expect(requests).toBe(1);
    fireEvent.click(screen.getByRole("button", { name: "Refresh now" }));
    await act(() => vi.advanceTimersByTimeAsync(1));
    expect(requests).toBe(2);
  });
});
