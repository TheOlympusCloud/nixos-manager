package logic

import "slices"

// RecipeSetting is one scalar option a recipe sets.
type RecipeSetting struct {
	Path  []string
	Value any
}

// Recipe is a ready-made NixOS service a machine can get by choosing it. Recipes only set scalar
// options: managed settings win over hand-written ones, so one never writes a list or an attribute
// set that would replace what the code defines.
type Recipe struct {
	ID, Name, Category, Summary string
	// URL is where to open it once deployed, when it has a web page.
	URL string
	// Settings: the first one says whether the recipe is on.
	Settings []RecipeSetting
}

func on(path ...string) RecipeSetting { return RecipeSetting{path, true} }

var Recipes = []Recipe{
	{ID: "jellyfin", Name: "Jellyfin", Category: "Media", URL: "http://<machine>:8096",
		Summary:  "Stream your films, series and music to any device.",
		Settings: []RecipeSetting{on("services", "jellyfin", "enable"), on("services", "jellyfin", "openFirewall")}},
	{ID: "immich", Name: "Immich", Category: "Media", URL: "http://<machine>:2283",
		Summary:  "Photo and video backup from your phone, with search and albums.",
		Settings: []RecipeSetting{on("services", "immich", "enable"), on("services", "immich", "openFirewall")}},
	{ID: "syncthing", Name: "Syncthing", Category: "Files",
		Summary:  "Keep folders in sync between machines, peer to peer. Its web page listens on localhost:8384.",
		Settings: []RecipeSetting{on("services", "syncthing", "enable"), on("services", "syncthing", "openDefaultPorts")}},
	{ID: "samba", Name: "Samba", Category: "Files",
		Summary:  "Windows and macOS file sharing. Define the shares in code.",
		Settings: []RecipeSetting{on("services", "samba", "enable"), on("services", "samba", "openFirewall")}},
	{ID: "home-assistant", Name: "Home Assistant", Category: "Home", URL: "http://<machine>:8123",
		Summary:  "Home automation for lights, sensors and ESPHome devices.",
		Settings: []RecipeSetting{on("services", "home-assistant", "enable"), on("services", "home-assistant", "openFirewall")}},
	{ID: "adguardhome", Name: "AdGuard Home", Category: "Network", URL: "http://<machine>:3000",
		Summary:  "Network-wide ad and tracker blocking DNS server.",
		Settings: []RecipeSetting{on("services", "adguardhome", "enable"), on("services", "adguardhome", "openFirewall")}},
	{ID: "avahi", Name: "mDNS (Avahi)", Category: "Network",
		Summary:  "Reach the machine as <name>.local and discover printers and shares.",
		Settings: []RecipeSetting{on("services", "avahi", "enable"), on("services", "avahi", "nssmdns4"), on("services", "avahi", "openFirewall")}},
	{ID: "docker", Name: "Docker", Category: "Containers",
		Summary:  "The Docker engine. Add users to the docker group to use it without sudo.",
		Settings: []RecipeSetting{on("virtualisation", "docker", "enable")}},
	{ID: "podman", Name: "Podman", Category: "Containers",
		Summary:  "Daemonless containers, with a docker-compatible command. Not alongside Docker.",
		Settings: []RecipeSetting{on("virtualisation", "podman", "enable"), on("virtualisation", "podman", "dockerCompat")}},
	{ID: "libvirtd", Name: "Virtual machines", Category: "Containers",
		Summary:  "KVM virtual machines with libvirt and the virt-manager app.",
		Settings: []RecipeSetting{on("virtualisation", "libvirtd", "enable"), on("programs", "virt-manager", "enable")}},
	{ID: "cockpit", Name: "Cockpit", Category: "Monitoring", URL: "https://<machine>:9090",
		Summary:  "A web page to watch the machine: logs, services, storage and a terminal.",
		Settings: []RecipeSetting{on("services", "cockpit", "enable"), on("services", "cockpit", "openFirewall")}},
	{ID: "node-exporter", Name: "Prometheus node exporter", Category: "Monitoring",
		Summary:  "CPU, memory, disk and network metrics on port 9100 for Prometheus.",
		Settings: []RecipeSetting{on("services", "prometheus", "exporters", "node", "enable"), on("services", "prometheus", "exporters", "node", "openFirewall")}},
	{ID: "smartd", Name: "Disk health (smartd)", Category: "Monitoring",
		Summary:  "Watches the disks’ SMART data and logs failing drives early.",
		Settings: []RecipeSetting{on("services", "smartd", "enable")}},
	{ID: "postgresql", Name: "PostgreSQL", Category: "Data",
		Summary:  "The PostgreSQL database, reachable locally.",
		Settings: []RecipeSetting{on("services", "postgresql", "enable")}},
	{ID: "ollama", Name: "Ollama", Category: "AI",
		Summary:  "Run language models locally; its API listens on localhost:11434.",
		Settings: []RecipeSetting{on("services", "ollama", "enable")}},
	{ID: "open-webui", Name: "Open WebUI", Category: "AI", URL: "http://<machine>:8080",
		Summary:  "A chat page for the models Ollama serves.",
		Settings: []RecipeSetting{on("services", "open-webui", "enable"), on("services", "open-webui", "openFirewall")}},
	{ID: "flatpak", Name: "Flatpak", Category: "Desktop",
		Summary:  "Install desktop apps from Flathub next to Nix packages.",
		Settings: []RecipeSetting{on("services", "flatpak", "enable")}},
	{ID: "bluetooth", Name: "Bluetooth", Category: "Desktop",
		Summary:  "Bluetooth devices, powered on at boot.",
		Settings: []RecipeSetting{on("hardware", "bluetooth", "enable"), on("hardware", "bluetooth", "powerOnBoot")}},
	{ID: "fwupd", Name: "Firmware updates", Category: "Desktop",
		Summary:  "Update BIOS and device firmware from LVFS with fwupdmgr.",
		Settings: []RecipeSetting{on("services", "fwupd", "enable")}},
}

// Categories are the recipes' categories, in catalog order.
var Categories = func() []string {
	var out []string
	for _, r := range Recipes {
		if !slices.Contains(out, r.Category) {
			out = append(out, r.Category)
		}
	}
	return out
}()
