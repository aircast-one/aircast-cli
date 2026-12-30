package publish

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

const (
	aircastOwner     = "aircast"
	localOwner       = "local"
	permissionFull   = "full"
	permissionCamera = "camera"
	permissionLogin  = "camera-login"
	permissionDrone  = "drone"
	permissionNet    = "network"
	roleVideo        = "video-output"
	settingSelect    = "select"
	maxDependencies  = 20
	maxCameras       = 10
)

var (
	namePattern     = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
	cameraPattern   = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	versionPattern  = regexp.MustCompile(`^(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})$`)
	argumentPattern = regexp.MustCompile(`^[A-Za-z0-9_./:=,@+-]+$`)
	modaliasPattern = regexp.MustCompile(`^[a-z0-9]+:[A-Za-z0-9*?_.,-]*[A-Za-z0-9]{4}[A-Za-z0-9*?_.,-]*$`)
	settingPattern  = regexp.MustCompile(`^[a-z][a-zA-Z0-9_]{0,39}$`)
	debianPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]+$`)
	interfaceName   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,14}$`)
	devicePort      = regexp.MustCompile(`^(lo$|eth|en[dopsx]|wlan|wl[opsx]|wwan|ww[opsx]|ppp|usb)`)
	serviceName     = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.@-]*\.service$`)
	permissions     = []string{permissionFull, permissionCamera, permissionLogin, "serial", "pins", permissionDrone, permissionNet}
	settingTypes    = []string{"", "text", "number", "password", settingSelect}
	sandboxedRoles  = []string{"link", "detections", roleVideo, "gimbal", "recordings", "player"}
	allRoles        = append(slices.Clone(sandboxedRoles), "mcp", "ground-station", "cloud", "remote-access", "video-export", "link-check")
	places          = []string{"menu", "camera", "flight", "watch"}
)

type Manifest struct {
	ID           string            `json:"id"`
	Version      string            `json:"version"`
	Name         string            `json:"name"`
	Author       string            `json:"author"`
	Summary      string            `json:"summary"`
	Run          []string          `json:"run"`
	Permissions  []string          `json:"permissions"`
	Packages     []string          `json:"packages"`
	Dependencies map[string]string `json:"dependencies"`
	Port         int               `json:"port"`
	Category     string            `json:"category"`
	Does         []string          `json:"does"`
	WorksWith    []string          `json:"worksWith"`
	Without      string            `json:"without"`
	Guide        *struct {
		Title string `json:"title"`
		URL   string `json:"url"`
	} `json:"guide"`
	Source     string   `json:"source"`
	Provides   []string `json:"provides"`
	Needs      []string `json:"needs"`
	Places     []string `json:"places"`
	MinAircast string   `json:"minAircast"`
	Icon       string   `json:"icon"`
	Hardware   []struct {
		Name     string `json:"name"`
		Modalias string `json:"modalias"`
	} `json:"hardware"`
	Setup []struct {
		Name        string `json:"name"`
		Label       string `json:"label"`
		Type        string `json:"type"`
		Value       string `json:"value"`
		Placeholder string `json:"placeholder"`
		Hint        string `json:"hint"`
		Options     []struct {
			Value string `json:"value"`
			Label string `json:"label"`
		} `json:"options"`
		Required bool `json:"required"`
	} `json:"setup"`
	Tunnel  *tunnel  `json:"tunnel"`
	Cameras []Camera `json:"cameras"`
}

type tunnel struct {
	Interface string         `json:"interface"`
	Port      uint16         `json:"port"`
	Networks  []netip.Prefix `json:"networks"`
	Identity  struct {
		File    string `json:"file"`
		Service string `json:"service"`
	} `json:"identity"`
}

func (t tunnel) valid() bool {
	inPlace, _ := path.Match("/var/lib/*/*.state", t.Identity.File)
	private := len(t.Networks) > 0 && !slices.ContainsFunc(t.Networks, func(p netip.Prefix) bool { return p.Bits() <= 0 })
	return interfaceName.MatchString(t.Interface) && !devicePort.MatchString(t.Interface) && t.Port > 0 && private &&
		inPlace && path.Clean(t.Identity.File) == t.Identity.File && serviceName.MatchString(t.Identity.Service)
}

func parseManifest(raw []byte) (Manifest, error) {
	var m Manifest
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return m, Problems{fmt.Sprintf("%s can't be read: %s", manifestFile, strings.TrimPrefix(err.Error(), "json: "))}
	}
	if _, err := dec.Token(); err != io.EOF {
		return m, Problems{manifestFile + " has something after the closing bracket"}
	}
	return m, nil
}

func isNamed(role string) bool { return strings.HasPrefix(role, "@") }

func knownRole(role string) bool {
	owner, name := splitID(role)
	named := role == "@"+owner+"/"+name && validOwner(owner) && namePattern.MatchString(name) && len(name) >= 3 && len(name) <= 40
	return named || slices.Contains(allRoles, role)
}

func (m Manifest) problems() Problems {
	var p Problems
	require := func(ok bool, format string, args ...any) {
		if !ok {
			p = append(p, fmt.Sprintf(format, args...))
		}
	}
	owner, name := splitID(m.ID)
	require(m.ID == "@"+owner+"/"+name && validOwner(owner), "id: write it as @owner/name, like @jane/hello-drone. The owner is your Aircast username or your organisation's")
	require(namePattern.MatchString(name) && len(name) >= 3 && len(name) <= 40, "id: after the owner, use 3 to 40 lowercase letters, digits and single dashes, starting with a letter")
	require(versionPattern.MatchString(m.Version), "version: use three numbers, like 1.0.0")
	for _, line := range []struct {
		field, value string
		most         int
	}{{"name", m.Name, 40}, {"author", m.Author, 60}, {"summary", m.Summary, 140}} {
		require(strings.TrimSpace(line.value) != "" && len([]rune(line.value)) <= line.most, "%s: write 1 to %d characters", line.field, line.most)
	}
	require(!strings.ContainsAny(m.Author, "<>,@"), "author: leave out < > , and @")
	if owner != aircastOwner {
		require(!strings.Contains(strings.ToLower(m.Author), aircastOwner), "author: write your own name, not Aircast's")
		require(!strings.Contains(strings.ToLower(m.Name), aircastOwner), "name: leave out Aircast, it is for Aircast's own extensions")
	}
	require(!slices.ContainsFunc(m.texts(), hasControl), "%s: text can't hold line breaks or invisible characters", manifestFile)
	require(m.Port == 0 || (m.Port >= 1024 && m.Port <= 65535), "port: use a number from 1024 to 65535")
	for _, name := range m.Permissions {
		require(slices.Contains(permissions, name), "permissions: %q isn't one of %s", name, strings.Join(permissions, ", "))
	}
	for _, name := range m.Provides {
		require(knownRole(name), "provides: %q isn't one of %s, or a role of your own like @jane/sprayer", name, strings.Join(allRoles, ", "))
		require(isNamed(name) || slices.Contains(sandboxedRoles, name) || slices.Contains(m.Permissions, permissionFull), "provides: %q needs the permission %q", name, permissionFull)
	}
	for _, name := range m.Needs {
		require(knownRole(name), "needs: %q isn't one of %s, or a role like @jane/sprayer", name, strings.Join(allRoles, ", "))
		require(!slices.Contains(m.Provides, name), "needs: leave out %q, because this extension provides it", name)
	}
	require(len(m.Needs) == 0 || m.Port != 0 || m.may(permissionDrone, permissionNet), "permissions: add %q, because other extensions are called through Aircast", permissionDrone)
	require(!slices.Contains(m.Permissions, permissionLogin) || m.MayAskDrone(), "permissions: add %q, because %q is read through Aircast", permissionDrone, permissionLogin)
	require(m.MinAircast == "" || versionPattern.MatchString(m.MinAircast), "minAircast: use three numbers, like 1.4.0")
	require(!slices.Contains(m.Provides, roleVideo) || m.may(permissionCamera), "permissions: add %q, because %q gets the cameras' video", permissionCamera, roleVideo)
	for _, name := range m.Places {
		require(slices.Contains(places, name), "places: %q isn't one of %s", name, strings.Join(places, ", "))
	}
	for _, name := range m.Packages {
		require(debianPattern.MatchString(name) && !strings.HasPrefix(name, aircastOwner) && !strings.HasPrefix(name, "ext-"), "packages: %q isn't the name of a Debian package", name)
	}
	require(len(m.Dependencies) <= maxDependencies, "dependencies: list at most %d extensions", maxDependencies)
	for _, id := range slices.Sorted(maps.Keys(m.Dependencies)) {
		owner, name := splitID(id)
		require(id == "@"+owner+"/"+name && validOwner(owner) && namePattern.MatchString(name), "dependencies: %q isn't the name of an extension, like @jane/hello-drone", id)
		require(id != m.ID, "dependencies: leave out %q, because it is this extension", id)
		require(versionPattern.MatchString(m.Dependencies[id]), "dependencies: give %s the oldest version that works, in three numbers like 1.0.0", id)
	}
	require(m.Tunnel == nil || (slices.Contains(m.Permissions, permissionFull) && m.Tunnel.valid()), "tunnel: needs the permission %q, and an interface, a port, networks and an identity like /var/lib/vpn/node.state", permissionFull)
	require(len(m.Cameras) <= maxCameras, "cameras: list at most %d cameras", maxCameras)
	for _, c := range m.Cameras {
		require(c.valid(), "cameras: give %q an id and a name in lowercase letters, digits and dashes, a label, the camera's local address in host, and the drone's address on the same network in cidr, like 192.168.144.2/24", c.ID)
		require(len([]rune(c.Label)) <= 40 && len([]rune(c.Models)) <= 140 && len([]rune(c.Note)) <= 80, "cameras: use at most 40 characters in label, 140 in models and 80 in note")
		require(c.Photo == "" || isHTTPS(c.Photo), "cameras: use an https:// address for the photo")
	}
	for _, h := range m.Hardware {
		require(strings.TrimSpace(h.Name) != "" && len([]rune(h.Name)) <= 40, "hardware: write a name of 1 to 40 characters")
		require(modaliasPattern.MatchString(h.Modalias), "hardware: %q doesn't name a device, like usb:v2C7Cp*", h.Modalias)
	}
	for _, f := range m.Setup {
		require(settingPattern.MatchString(f.Name) && strings.TrimSpace(f.Label) != "", "setup: give each setting a name of letters, digits and _ that starts with a lowercase letter, and a label")
		require(slices.Contains(settingTypes, f.Type), "setup: %q isn't one of %s", f.Type, strings.Join(settingTypes[1:], ", "))
		require((f.Type == settingSelect) == (len(f.Options) > 0), "setup: %s needs options, and only a select has them", f.Name)
	}
	require(m.Guide == nil || (m.Guide.Title != "" && isHTTPS(m.Guide.URL)), "guide: add a title and an https:// address")
	require(m.Source == "" || isHTTPS(m.Source), "source: use an https:// address")
	require(len(m.Run) > 0, "run: say how to start the program, like [\"python3\", \"main.py\"]")
	require(!slices.ContainsFunc(m.Run, func(arg string) bool { return !argumentPattern.MatchString(arg) }), "run: use only letters, digits and _ . / : = , @ + - in each part")
	return p
}

func (m Manifest) MayAskDrone() bool {
	return m.Port != 0 || m.may(permissionDrone, permissionNet)
}

func (m Manifest) may(any ...string) bool {
	return slices.Contains(m.Permissions, permissionFull) || slices.ContainsFunc(any, func(name string) bool { return slices.Contains(m.Permissions, name) })
}

func (m Manifest) texts() []string {
	all := slices.Concat([]string{m.Name, m.Author, m.Summary, m.Category, m.Without, m.Source}, m.Does, m.WorksWith)
	if m.Guide != nil {
		all = append(all, m.Guide.Title, m.Guide.URL)
	}
	for _, c := range m.Cameras {
		all = append(all, c.Label, c.Models, c.Note, c.Photo)
	}
	for _, h := range m.Hardware {
		all = append(all, h.Name)
	}
	for _, f := range m.Setup {
		all = append(all, f.Label, f.Value, f.Placeholder, f.Hint)
		for _, o := range f.Options {
			all = append(all, o.Value, o.Label)
		}
	}
	return all
}

func splitID(id string) (owner, name string) {
	owner, name, _ = strings.Cut(strings.TrimPrefix(id, "@"), "/")
	return owner, name
}

func validOwner(owner string) bool {
	return namePattern.MatchString(owner) && len(owner) >= 3 && len(owner) <= 39 && owner != localOwner &&
		(owner == aircastOwner || !strings.HasPrefix(owner, aircastOwner))
}

func hasControl(text string) bool {
	return strings.ContainsFunc(text, func(r rune) bool { return !unicode.IsPrint(r) })
}

func isHTTPS(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil
}
