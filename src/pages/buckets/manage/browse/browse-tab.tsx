import { useSearchParams } from "react-router-dom";
import { Card } from "react-daisyui";
import { Search, X } from "lucide-react";

import ObjectList from "./object-list";
import { useEffect, useState } from "react";
import ObjectListNavigator from "./object-list-navigator";
import Actions from "./actions";
import { useBucketContext } from "../context";
import ShareDialog from "./share-dialog";
import BulkActions from "./bulk-actions";
import MediaViewer from "./media-viewer";
import SearchResults from "./search-results";
import DropZone from "./drop-zone";
import Input from "@/components/ui/input";
import Button from "@/components/ui/button";
import { useDebounce } from "@/hooks/useDebounce";
import { useMediaQuery } from "@/hooks/useMediaQuery";

const MIN_SEARCH_QUERY_LENGTH = 2;

const getInitialPrefixes = (searchParams: URLSearchParams) => {
  const prefix = searchParams.get("prefix");
  if (prefix) {
    const paths = prefix.split("/").filter((p) => p);
    return paths.map((_, i) => paths.slice(0, i + 1).join("/") + "/");
  }
  return [];
};

const BrowseTab = () => {
  const { bucket, browseName } = useBucketContext();
  const [searchParams, setSearchParams] = useSearchParams();
  const [prefixHistory, setPrefixHistory] = useState<string[]>(
    getInitialPrefixes(searchParams)
  );
  const [curPrefix, setCurPrefix] = useState(prefixHistory.length - 1);
  const [selected, setSelected] = useState<Set<string>>(new Set());

  const [search, setSearch] = useState("");
  // Below Tailwind's md breakpoint the toolbar squeezes the search box, and
  // on the narrowest phones (360 px) even a short hint gets cut off.
  const isNarrow = useMediaQuery("(max-width: 767px)");
  const isTiny = useMediaQuery("(max-width: 379px)");
  const [debouncedSearch, setDebouncedSearch] = useState("");
  const debouncedSetSearch = useDebounce(setDebouncedSearch, 300);

  const onSearchChange = (value: string) => {
    setSearch(value);
    debouncedSetSearch(value);
  };

  const clearSearch = () => {
    setSearch("");
    setDebouncedSearch("");
  };

  // Mirrors navigation into the URL, and only navigation: setSearchParams
  // changes identity with every URL change, so listing it (or searchParams)
  // would make this effect re-run on its own write.
  useEffect(() => {
    const prefix = prefixHistory[curPrefix] || "";
    const newParams = new URLSearchParams(searchParams);
    newParams.set("prefix", prefix);
    setSearchParams(newParams);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [curPrefix]);

  // Selection is scoped to the current prefix by design: navigating clears it.
  useEffect(() => {
    setSelected(new Set());
  }, [curPrefix]);

  // Navigating (breadcrumb, back/forward, or a search result's own click)
  // clears the search — all of those go through setCurPrefix, either
  // directly (ObjectListNavigator) or via gotoPrefix below.
  useEffect(() => {
    setSearch("");
    setDebouncedSearch("");
  }, [curPrefix]);

  const gotoPrefix = (prefix: string) => {
    const history = prefixHistory.slice(0, curPrefix + 1);
    setPrefixHistory([...history, prefix]);
    setCurPrefix(history.length);
  };

  if (!bucket.keys.find((k) => k.permissions.read && k.permissions.write)) {
    return (
      <div className="p-4 min-h-[200px] flex flex-col items-center justify-center">
        <p className="text-center max-w-sm">
          Browsing needs a key with read and write access to this bucket.
          Allow one in the Permissions tab.
        </p>
      </div>
    );
  }

  const prefix = prefixHistory[curPrefix] || "";
  const isSearching = debouncedSearch.trim().length >= MIN_SEARCH_QUERY_LENGTH;

  return (
    <div>
      <Card className="pb-2">
        <ObjectListNavigator
          curPrefix={curPrefix}
          setCurPrefix={setCurPrefix}
          prefixHistory={prefixHistory}
          actions={
            <>
              {/* Below md the search box shrinks to fit beside the buttons
                  instead of pushing the upload button out of the card. */}
              <div className="flex items-center gap-1 max-md:min-w-0 max-md:flex-1">
                <Input
                  className="max-md:w-full max-md:min-w-0"
                  aria-label="Search objects"
                  // The long hint does not fit beside the buttons on a phone.
                  placeholder={
                    isTiny
                      ? "Search…"
                      : isNarrow
                      ? "Search folder…"
                      : "Search this folder and below…"
                  }
                  value={search}
                  onChange={(e) => onSearchChange(e.target.value)}
                />
                {search ? (
                  <Button
                    icon={X}
                    color="ghost"
                    aria-label="Clear search"
                    onClick={clearSearch}
                  />
                ) : (
                  <Search
                    size={18}
                    className="text-base-content/40 shrink-0"
                    aria-hidden="true"
                  />
                )}
              </div>
              <Actions prefix={prefix} />
            </>
          }
        />

        {selected.size > 0 && (
          <BulkActions
            browseName={browseName}
            selected={selected}
            setSelected={setSelected}
          />
        )}

        <DropZone prefix={prefix}>
          {isSearching ? (
            <SearchResults
              bucket={browseName}
              prefix={prefix}
              query={debouncedSearch}
              onNavigate={(p) => {
                clearSearch();
                gotoPrefix(p);
              }}
            />
          ) : (
            <ObjectList
              prefix={prefix}
              onPrefixChange={gotoPrefix}
              selected={selected}
              setSelected={setSelected}
            />
          )}
        </DropZone>

        <ShareDialog />
        <MediaViewer />
      </Card>
    </div>
  );
};

export default BrowseTab;
