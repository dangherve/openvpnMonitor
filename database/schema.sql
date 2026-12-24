CREATE DATABASE IF NOT EXISTS openvpn_monitor
    CHARACTER SET utf8mb4 COLLATE utf8mb4_bin;
USE openvpn_monitor;

-- Each physical server owns only rows with its own server identifier.
CREATE TABLE IF NOT EXISTS instances (
    server VARCHAR(64) NOT NULL,
    name VARCHAR(64) NOT NULL,
    protocol VARCHAR(8) NOT NULL,
    stale_timeout INT UNSIGNED NOT NULL,
    status ENUM('ok', 'error') NOT NULL,
    snapshot_at BIGINT UNSIGNED NULL,
    checked_at BIGINT UNSIGNED NOT NULL,
    error_message VARCHAR(255) NULL,
    PRIMARY KEY (server, name)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS clients (
    server VARCHAR(64) NOT NULL,
    instance VARCHAR(64) NOT NULL,
    common_name VARCHAR(255) NOT NULL,
    virtual_ipv4 VARCHAR(45) NULL,
    virtual_ipv6 VARCHAR(45) NULL,
    real_address VARCHAR(255) NULL,
    connected BOOLEAN NOT NULL,
    connected_since BIGINT UNSIGNED NULL,
    first_seen BIGINT UNSIGNED NOT NULL,
    last_seen BIGINT UNSIGNED NOT NULL,
    disconnected_at BIGINT UNSIGNED NULL,
    bytes_received BIGINT UNSIGNED NOT NULL,
    bytes_sent BIGINT UNSIGNED NOT NULL,
    PRIMARY KEY (server, instance, common_name),
    CONSTRAINT clients_instance FOREIGN KEY (server, instance)
        REFERENCES instances (server, name)
) ENGINE=InnoDB;
