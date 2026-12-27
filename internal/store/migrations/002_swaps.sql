CREATE TABLE swaps (
    container_id   TEXT    PRIMARY KEY,
    restart_policy TEXT    NOT NULL,
    max_retries    INTEGER NOT NULL,
    running        INTEGER NOT NULL,
    paused         INTEGER NOT NULL
);
