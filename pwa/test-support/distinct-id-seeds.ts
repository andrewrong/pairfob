/**
 * The diagnostics modules seed connect_id and recovery_id from the clock when they
 * load, so the two are equal only if both load within one millisecond. Advance the
 * clock on every reading so they never are. Import this before those modules.
 */
let now = Date.now();
Date.now = () => ++now;
