-- Disposable lab data only. Neither table suppresses duplicate deliveries.
CREATE TABLE depot_credit (
    depot text PRIMARY KEY,
    credits bigint NOT NULL,
    units bigint NOT NULL,
    cents bigint NOT NULL
);
CREATE TABLE return_audit (
    depot text NOT NULL,
    desk text NOT NULL,
    inspected boolean NOT NULL,
    ticket text NOT NULL,
    submission text NOT NULL
);
