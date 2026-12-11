BEGIN;

WITH panel_specs(panel_name) AS (
  VALUES
    ('WAN Gateways'),
    ('Core Routers'),
    ('Distribution Switches'),
    ('Access Switches'),
    ('Firewall Cluster'),
    ('Load Balancers'),
    ('DNS and DHCP'),
    ('Monitoring Stack'),
    ('Storage Fabric'),
    ('Wireless Controllers'),
    ('Branch Edge'),
    ('Lab Network')
)
INSERT INTO panels (dashboard_id, name)
SELECT 1, ps.panel_name
FROM panel_specs ps
WHERE NOT EXISTS (
  SELECT 1
  FROM panels p
  WHERE p.dashboard_id = 1
    AND p.name = ps.panel_name
);

WITH device_specs(panel_name, device_name, ip, device_type, is_critical) AS (
  VALUES
    ('WAN Gateways', 'ISP Edge Router 01', '10.60.1.1', 'Router', true),
    ('WAN Gateways', 'ISP Edge Router 02', '10.60.1.2', 'Router', true),
    ('WAN Gateways', 'MPLS Gateway 01', '10.60.1.3', 'Router', true),
    ('WAN Gateways', 'SD-WAN Gateway 01', '10.60.1.4', 'Router', false),
    ('WAN Gateways', 'Internet Handoff Switch', '10.60.1.5', 'Switch', false),
    ('WAN Gateways', 'Provider CPE Monitor', '10.60.1.6', 'End Device', false),

    ('Core Routers', 'Core Router A', '10.60.2.1', 'Router', true),
    ('Core Routers', 'Core Router B', '10.60.2.2', 'Router', true),
    ('Core Routers', 'Backbone Router 01', '10.60.2.3', 'Router', true),
    ('Core Routers', 'Route Reflector 01', '10.60.2.4', 'Router', false),
    ('Core Routers', 'Core Telemetry Probe', '10.60.2.5', 'End Device', false),
    ('Core Routers', 'Transit Peering Node', '10.60.2.6', 'Router', false),

    ('Distribution Switches', 'Distribution SW 01', '10.60.3.1', 'Switch', true),
    ('Distribution Switches', 'Distribution SW 02', '10.60.3.2', 'Switch', true),
    ('Distribution Switches', 'Aggregation SW 01', '10.60.3.3', 'Switch', false),
    ('Distribution Switches', 'Aggregation SW 02', '10.60.3.4', 'Switch', false),
    ('Distribution Switches', 'Fiber Uplink Monitor', '10.60.3.5', 'End Device', false),
    ('Distribution Switches', 'Redundant Fabric Link', '10.60.3.6', 'Switch', false),

    ('Access Switches', 'Access SW Floor 1', '10.60.4.1', 'Switch', false),
    ('Access Switches', 'Access SW Floor 2', '10.60.4.2', 'Switch', false),
    ('Access Switches', 'Access SW Floor 3', '10.60.4.3', 'Switch', false),
    ('Access Switches', 'Access SW Floor 4', '10.60.4.4', 'Switch', false),
    ('Access Switches', 'PoE Access SW 01', '10.60.4.5', 'Switch', false),
    ('Access Switches', 'IDF Health Probe', '10.60.4.6', 'End Device', false),

    ('Firewall Cluster', 'Firewall Primary', '10.60.5.1', 'Firewall', true),
    ('Firewall Cluster', 'Firewall Secondary', '10.60.5.2', 'Firewall', true),
    ('Firewall Cluster', 'DMZ Firewall 01', '10.60.5.3', 'Firewall', true),
    ('Firewall Cluster', 'VPN Gateway 01', '10.60.5.4', 'Firewall', true),
    ('Firewall Cluster', 'NAT Monitor Node', '10.60.5.5', 'End Device', false),
    ('Firewall Cluster', 'Policy Audit Probe', '10.60.5.6', 'Server', false),

    ('Load Balancers', 'App LB 01', '10.60.6.1', 'Server', true),
    ('Load Balancers', 'App LB 02', '10.60.6.2', 'Server', true),
    ('Load Balancers', 'API LB 01', '10.60.6.3', 'Server', true),
    ('Load Balancers', 'API LB 02', '10.60.6.4', 'Server', true),
    ('Load Balancers', 'VIP Monitor 01', '10.60.6.5', 'End Device', false),
    ('Load Balancers', 'Health Check Relay', '10.60.6.6', 'Server', false),

    ('DNS and DHCP', 'Internal DNS 01', '10.60.7.1', 'Server', true),
    ('DNS and DHCP', 'Internal DNS 02', '10.60.7.2', 'Server', true),
    ('DNS and DHCP', 'DHCP Server 01', '10.60.7.3', 'Server', true),
    ('DNS and DHCP', 'DHCP Server 02', '10.60.7.4', 'Server', true),
    ('DNS and DHCP', 'Resolver Probe 01', '10.60.7.5', 'End Device', false),
    ('DNS and DHCP', 'Lease Monitor 01', '10.60.7.6', 'Server', false),

    ('Monitoring Stack', 'Prometheus Node 01', '10.60.8.1', 'Server', true),
    ('Monitoring Stack', 'Grafana Node 01', '10.60.8.2', 'Server', true),
    ('Monitoring Stack', 'Alertmanager 01', '10.60.8.3', 'Server', true),
    ('Monitoring Stack', 'Syslog Collector 01', '10.60.8.4', 'Server', false),
    ('Monitoring Stack', 'SNMP Poller 01', '10.60.8.5', 'Server', false),
    ('Monitoring Stack', 'Trace Probe 01', '10.60.8.6', 'End Device', false),

    ('Storage Fabric', 'Storage SW A', '10.60.9.1', 'Switch', true),
    ('Storage Fabric', 'Storage SW B', '10.60.9.2', 'Switch', true),
    ('Storage Fabric', 'NAS Head 01', '10.60.9.3', 'Server', true),
    ('Storage Fabric', 'SAN Gateway 01', '10.60.9.4', 'Server', true),
    ('Storage Fabric', 'Backup Proxy 01', '10.60.9.5', 'Server', false),
    ('Storage Fabric', 'Storage Latency Probe', '10.60.9.6', 'End Device', false),

    ('Wireless Controllers', 'WLC Primary', '10.60.10.1', 'Server', true),
    ('Wireless Controllers', 'WLC Secondary', '10.60.10.2', 'Server', true),
    ('Wireless Controllers', 'Campus AP Gateway', '10.60.10.3', 'Router', false),
    ('Wireless Controllers', 'Guest WiFi Anchor', '10.60.10.4', 'Firewall', false),
    ('Wireless Controllers', 'RF Health Probe', '10.60.10.5', 'End Device', false),
    ('Wireless Controllers', 'SSID Monitor Node', '10.60.10.6', 'End Device', false),

    ('Branch Edge', 'Branch Router North', '10.60.11.1', 'Router', true),
    ('Branch Edge', 'Branch Router South', '10.60.11.2', 'Router', true),
    ('Branch Edge', 'Branch Firewall 01', '10.60.11.3', 'Firewall', true),
    ('Branch Edge', 'Branch Access SW 01', '10.60.11.4', 'Switch', false),
    ('Branch Edge', 'Branch WAN Probe', '10.60.11.5', 'End Device', false),
    ('Branch Edge', 'LTE Backup Modem', '10.60.11.6', 'Router', false),

    ('Lab Network', 'Lab Core SW 01', '10.60.12.1', 'Switch', false),
    ('Lab Network', 'Lab Router 01', '10.60.12.2', 'Router', false),
    ('Lab Network', 'Lab Firewall 01', '10.60.12.3', 'Firewall', false),
    ('Lab Network', 'Lab Server 01', '10.60.12.4', 'Server', false),
    ('Lab Network', 'Lab Workstation 01', '10.60.12.5', 'End Device', false),
    ('Lab Network', 'Lab Packet Probe', '10.60.12.6', 'End Device', false)
)
INSERT INTO targets (ip)
SELECT DISTINCT ds.ip::inet
FROM device_specs ds
ON CONFLICT (ip) DO UPDATE SET ip = EXCLUDED.ip;

WITH device_specs(panel_name, device_name, ip, device_type, is_critical) AS (
  VALUES
    ('WAN Gateways', 'ISP Edge Router 01', '10.60.1.1', 'Router', true),
    ('WAN Gateways', 'ISP Edge Router 02', '10.60.1.2', 'Router', true),
    ('WAN Gateways', 'MPLS Gateway 01', '10.60.1.3', 'Router', true),
    ('WAN Gateways', 'SD-WAN Gateway 01', '10.60.1.4', 'Router', false),
    ('WAN Gateways', 'Internet Handoff Switch', '10.60.1.5', 'Switch', false),
    ('WAN Gateways', 'Provider CPE Monitor', '10.60.1.6', 'End Device', false),

    ('Core Routers', 'Core Router A', '10.60.2.1', 'Router', true),
    ('Core Routers', 'Core Router B', '10.60.2.2', 'Router', true),
    ('Core Routers', 'Backbone Router 01', '10.60.2.3', 'Router', true),
    ('Core Routers', 'Route Reflector 01', '10.60.2.4', 'Router', false),
    ('Core Routers', 'Core Telemetry Probe', '10.60.2.5', 'End Device', false),
    ('Core Routers', 'Transit Peering Node', '10.60.2.6', 'Router', false),

    ('Distribution Switches', 'Distribution SW 01', '10.60.3.1', 'Switch', true),
    ('Distribution Switches', 'Distribution SW 02', '10.60.3.2', 'Switch', true),
    ('Distribution Switches', 'Aggregation SW 01', '10.60.3.3', 'Switch', false),
    ('Distribution Switches', 'Aggregation SW 02', '10.60.3.4', 'Switch', false),
    ('Distribution Switches', 'Fiber Uplink Monitor', '10.60.3.5', 'End Device', false),
    ('Distribution Switches', 'Redundant Fabric Link', '10.60.3.6', 'Switch', false),

    ('Access Switches', 'Access SW Floor 1', '10.60.4.1', 'Switch', false),
    ('Access Switches', 'Access SW Floor 2', '10.60.4.2', 'Switch', false),
    ('Access Switches', 'Access SW Floor 3', '10.60.4.3', 'Switch', false),
    ('Access Switches', 'Access SW Floor 4', '10.60.4.4', 'Switch', false),
    ('Access Switches', 'PoE Access SW 01', '10.60.4.5', 'Switch', false),
    ('Access Switches', 'IDF Health Probe', '10.60.4.6', 'End Device', false),

    ('Firewall Cluster', 'Firewall Primary', '10.60.5.1', 'Firewall', true),
    ('Firewall Cluster', 'Firewall Secondary', '10.60.5.2', 'Firewall', true),
    ('Firewall Cluster', 'DMZ Firewall 01', '10.60.5.3', 'Firewall', true),
    ('Firewall Cluster', 'VPN Gateway 01', '10.60.5.4', 'Firewall', true),
    ('Firewall Cluster', 'NAT Monitor Node', '10.60.5.5', 'End Device', false),
    ('Firewall Cluster', 'Policy Audit Probe', '10.60.5.6', 'Server', false),

    ('Load Balancers', 'App LB 01', '10.60.6.1', 'Server', true),
    ('Load Balancers', 'App LB 02', '10.60.6.2', 'Server', true),
    ('Load Balancers', 'API LB 01', '10.60.6.3', 'Server', true),
    ('Load Balancers', 'API LB 02', '10.60.6.4', 'Server', true),
    ('Load Balancers', 'VIP Monitor 01', '10.60.6.5', 'End Device', false),
    ('Load Balancers', 'Health Check Relay', '10.60.6.6', 'Server', false),

    ('DNS and DHCP', 'Internal DNS 01', '10.60.7.1', 'Server', true),
    ('DNS and DHCP', 'Internal DNS 02', '10.60.7.2', 'Server', true),
    ('DNS and DHCP', 'DHCP Server 01', '10.60.7.3', 'Server', true),
    ('DNS and DHCP', 'DHCP Server 02', '10.60.7.4', 'Server', true),
    ('DNS and DHCP', 'Resolver Probe 01', '10.60.7.5', 'End Device', false),
    ('DNS and DHCP', 'Lease Monitor 01', '10.60.7.6', 'Server', false),

    ('Monitoring Stack', 'Prometheus Node 01', '10.60.8.1', 'Server', true),
    ('Monitoring Stack', 'Grafana Node 01', '10.60.8.2', 'Server', true),
    ('Monitoring Stack', 'Alertmanager 01', '10.60.8.3', 'Server', true),
    ('Monitoring Stack', 'Syslog Collector 01', '10.60.8.4', 'Server', false),
    ('Monitoring Stack', 'SNMP Poller 01', '10.60.8.5', 'Server', false),
    ('Monitoring Stack', 'Trace Probe 01', '10.60.8.6', 'End Device', false),

    ('Storage Fabric', 'Storage SW A', '10.60.9.1', 'Switch', true),
    ('Storage Fabric', 'Storage SW B', '10.60.9.2', 'Switch', true),
    ('Storage Fabric', 'NAS Head 01', '10.60.9.3', 'Server', true),
    ('Storage Fabric', 'SAN Gateway 01', '10.60.9.4', 'Server', true),
    ('Storage Fabric', 'Backup Proxy 01', '10.60.9.5', 'Server', false),
    ('Storage Fabric', 'Storage Latency Probe', '10.60.9.6', 'End Device', false),

    ('Wireless Controllers', 'WLC Primary', '10.60.10.1', 'Server', true),
    ('Wireless Controllers', 'WLC Secondary', '10.60.10.2', 'Server', true),
    ('Wireless Controllers', 'Campus AP Gateway', '10.60.10.3', 'Router', false),
    ('Wireless Controllers', 'Guest WiFi Anchor', '10.60.10.4', 'Firewall', false),
    ('Wireless Controllers', 'RF Health Probe', '10.60.10.5', 'End Device', false),
    ('Wireless Controllers', 'SSID Monitor Node', '10.60.10.6', 'End Device', false),

    ('Branch Edge', 'Branch Router North', '10.60.11.1', 'Router', true),
    ('Branch Edge', 'Branch Router South', '10.60.11.2', 'Router', true),
    ('Branch Edge', 'Branch Firewall 01', '10.60.11.3', 'Firewall', true),
    ('Branch Edge', 'Branch Access SW 01', '10.60.11.4', 'Switch', false),
    ('Branch Edge', 'Branch WAN Probe', '10.60.11.5', 'End Device', false),
    ('Branch Edge', 'LTE Backup Modem', '10.60.11.6', 'Router', false),

    ('Lab Network', 'Lab Core SW 01', '10.60.12.1', 'Switch', false),
    ('Lab Network', 'Lab Router 01', '10.60.12.2', 'Router', false),
    ('Lab Network', 'Lab Firewall 01', '10.60.12.3', 'Firewall', false),
    ('Lab Network', 'Lab Server 01', '10.60.12.4', 'Server', false),
    ('Lab Network', 'Lab Workstation 01', '10.60.12.5', 'End Device', false),
    ('Lab Network', 'Lab Packet Probe', '10.60.12.6', 'End Device', false)
)
INSERT INTO devices (panel_id, user_id, name, target_id, type, is_critical)
SELECT p.id, 1, ds.device_name, t.id, ds.device_type, ds.is_critical
FROM device_specs ds
JOIN panels p
  ON p.dashboard_id = 1
 AND p.name = ds.panel_name
JOIN targets t
  ON host(t.ip) = ds.ip
WHERE NOT EXISTS (
  SELECT 1
  FROM devices d
  WHERE d.panel_id = p.id
    AND d.name = ds.device_name
);

COMMIT;
