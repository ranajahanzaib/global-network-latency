# Accessibility

## Current status

The interface has received focused accessibility and responsive implementation checks, but a full WCAG 2.2 AA audit and complete manual screen-reader review have not been completed. This page documents a repeatable review procedure; it is not a conformance claim. See [limitations](limitations.md) for known scope constraints.

## Review procedure

Run the local application with representative artifacts present and absent so both populated and unavailable states are reviewed:

```sh
make dev
```

Review at desktop and mobile widths. Check that:

- All links, filters, menus, tables, and dialogs can be reached and operated with a keyboard, with a visible focus indicator and a logical focus order.
- Form controls have persistent accessible names; errors are associated with the relevant control and are not communicated by color alone.
- Text and interactive states have sufficient contrast, and zoom/reflow do not hide content or controls.
- Headings and landmarks communicate page structure. Data tables have meaningful headers and charts have an accessible title, summary, and equivalent inspectable values.
- Loading, empty, error, and unavailable states are announced appropriately and do not rely only on animation or color.
- Motion can be reduced where applicable; controls have usable target sizes and do not overlap at narrow widths.

Use automated checks such as axe-core as a supplement, not a replacement, for keyboard, zoom, and screen-reader review. Record browser, viewport, assistive technology, route, data state, findings, and follow-up in the review report. Recheck changed routes and shared components after fixes. The current frontend test suite does not provide a complete automated WCAG audit.

## Data visualization considerations

Do not rely on color alone for anomaly severity, map categories, or chart series. Provide labels or patterns, explain units and date ranges, distinguish missing data from zero, and include text or tabular alternatives for interactive visualizations. Keep UTC recency and data coverage explicit so visual presentation does not imply live or complete measurements.
