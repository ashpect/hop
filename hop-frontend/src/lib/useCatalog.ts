import { useQuery } from "@tanstack/react-query";
import { getResources } from "../api/access";
import type { CatalogEntry } from "../types";

// useCatalog — the receiver-agnostic builtin+custom resource catalog for the
// logged-in user (GET /resources). Shared by Resources, RequestAccess and
// AccessCheck so the type/permission selects stay live (no hardcoded enums).
export function useCatalog(): {
  catalog: CatalogEntry[];
  isLoading: boolean;
} {
  const { data, isLoading } = useQuery({
    queryKey: ["resources"],
    queryFn: getResources,
  });
  return { catalog: data?.resources ?? [], isLoading };
}
