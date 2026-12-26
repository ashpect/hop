// For the tests: a page rendered to markup in a mode, at an address, with the
// reads it makes already answered (query key, data; an Error for a read that
// failed). words is its text.
import type { ReactElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter, Route, Routes, type InitialEntry } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ModeContext, type Mode } from "./mode";

export function renderPage(el: ReactElement, mode: Mode, data: [unknown[], unknown][] = [], at: InitialEntry = "/", path = "*") {
  const qc = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity, retry: false, retryOnMount: false } } });
  for (const [k, v] of data)
    if (v instanceof Error) qc.getQueryCache().build(qc, { queryKey: k }).setState({ status: "error", error: v });
    else qc.setQueryData(k, v);
  const html = renderToStaticMarkup(
    <ModeContext.Provider value={mode}>
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={[at]}>
          <Routes>
            <Route path={path} element={el} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>
    </ModeContext.Provider>,
  );
  return { html, words: html.replace(/<[^>]+>/g, " ").replace(/\s+/g, " ").trim() };
}
