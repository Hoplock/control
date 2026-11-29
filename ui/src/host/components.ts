// THE COMPONENT SET, AS A HOST'S SCREEN IS HANDED IT (0073; PLAN M20;
// DESIGN.md §7). Every family in ui/src/components/, as it is: a host's
// screens build from these and never from a set of their own, so that there
// is one design on the page, one status vocabulary (STATUS) and one set of
// checks (DESIGN.md §10) — and a host's build carries none of it.

import * as Badge from "../components/Badge";
import * as Button from "../components/Button";
import * as ChipEditor from "../components/ChipEditor";
import * as Code from "../components/Code";
import * as Combobox from "../components/Combobox";
import * as CopyableId from "../components/CopyableId";
import * as DataTable from "../components/DataTable";
import * as Dialog from "../components/Dialog";
import * as Diff from "../components/Diff";
import * as FeedLag from "../components/FeedLag";
import * as Field from "../components/Field";
import * as FilterBar from "../components/FilterBar";
import * as Ident from "../components/Ident";
import * as Menu from "../components/Menu";
import * as Notice from "../components/Notice";
import * as PageHeader from "../components/PageHeader";
import * as Pagination from "../components/Pagination";
import * as SortableList from "../components/SortableList";
import * as States from "../components/States";
import * as Status from "../components/Status";
import * as Tabs from "../components/Tabs";
import * as TimeRange from "../components/TimeRange";
import * as Timeline from "../components/Timeline";
import * as Timestamp from "../components/Timestamp";
import * as Toast from "../components/Toast";
import * as Tree from "../components/Tree";
import * as ViewLinks from "../components/ViewLinks";
import * as VisuallyHidden from "../components/VisuallyHidden";

export const COMPONENTS = Object.freeze({
  ...Badge,
  ...Button,
  ...ChipEditor,
  ...Code,
  ...Combobox,
  ...CopyableId,
  ...DataTable,
  ...Dialog,
  ...Diff,
  ...FeedLag,
  ...Field,
  ...FilterBar,
  ...Ident,
  ...Menu,
  ...Notice,
  ...PageHeader,
  ...Pagination,
  ...SortableList,
  ...States,
  ...Status,
  ...Tabs,
  ...TimeRange,
  ...Timeline,
  ...Timestamp,
  ...Toast,
  ...Tree,
  ...ViewLinks,
  ...VisuallyHidden,
});
