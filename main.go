package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/pflag"
)

type Node struct {
	ID      int
	Desc    string
	Dir     string
	Default bool
}

var (
	titleStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#FAFAFA")).
			Background(lipgloss.Color("#7D56F4")).
			Padding(0, 1).
			Bold(true)

	successStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#04B575")).
			Bold(true)

	errorStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#FF5F87")).
			Bold(true)

	infoStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#61AFEF"))

	volumeStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#E5C07B")).
			Bold(true)
)

var (
	reHeader = regexp.MustCompile(`^id (\d+),`)
	reMedia  = regexp.MustCompile(`media.class = "([^"]+)"`)
	reDesc   = regexp.MustCompile(`node.description = "([^"]+)"`)
	reWPLine = regexp.MustCompile(`^(\*)?\s*(\d+)\.`)
	reVol    = regexp.MustCompile(`([0-9]+\.[0-9]+)`)
)

func sh(args ...string) (string, error) {
	out, err := exec.Command(args[0], args[1:]...).Output()
	return string(out), err
}

func defaultIDs() (outID, inID int) {
	out, err := sh("wpctl", "status", "--name")
	if err != nil {
		return 0, 0
	}

	scan := bufio.NewScanner(strings.NewReader(out))
	section := ""
	for scan.Scan() {
		l := scan.Text()
		switch {
		case strings.HasPrefix(l, "Sinks:"):
			section = "output"
			continue
		case strings.HasPrefix(l, "Sources:"):
			section = "input"
			continue
		case strings.HasSuffix(l, ":"):
			section = ""
		}
		if section == "" {
			continue
		}
		if m := reWPLine.FindStringSubmatch(l); m != nil && m[1] == "*" {
			id, _ := strconv.Atoi(m[2])
			if section == "output" {
				outID = id
			} else {
				inID = id
			}
		}
	}
	return
}

func listNodes() ([]Node, error) {
	txt, err := sh("pw-cli", "list-objects", "Node")
	if err != nil {
		return nil, err
	}

	var nodes []Node
	var cur Node

	for raw := range strings.SplitSeq(txt, "\n") {
		l := strings.TrimSpace(raw)
		if l == "" {
			continue
		}
		if m := reHeader.FindStringSubmatch(l); m != nil {
			if cur.ID != 0 {
				nodes = append(nodes, cur)
			}
			id, _ := strconv.Atoi(m[1])
			cur = Node{ID: id, Desc: "(no name)"}
			continue
		}
		if m := reMedia.FindStringSubmatch(l); m != nil {
			switch {
			case strings.HasPrefix(m[1], "Audio/Sink"):
				cur.Dir = "output"
			case strings.HasPrefix(m[1], "Audio/Source"):
				cur.Dir = "input"
			}
			continue
		}
		if m := reDesc.FindStringSubmatch(l); m != nil {
			cur.Desc = m[1]
			continue
		}
	}
	if cur.ID != 0 {
		nodes = append(nodes, cur)
	}

	defOut, defIn := defaultIDs()
	for i := range nodes {
		if nodes[i].Dir == "output" && nodes[i].ID == defOut {
			nodes[i].Default = true
		}
		if nodes[i].Dir == "input" && nodes[i].ID == defIn {
			nodes[i].Default = true
		}
	}
	return nodes, nil
}

func currentVolume() (int, bool) {
	out, err := sh("wpctl", "get-volume", "@DEFAULT_AUDIO_SINK@")
	if err != nil {
		return 100, false
	}

	isMuted := strings.Contains(out, "MUTED")

	if strings.Contains(out, "Volume:") {
		volParts := strings.Split(out, "Volume:")
		if len(volParts) > 1 {
			volStr := strings.TrimSpace(volParts[1])
			if volFloat, err := strconv.ParseFloat(volStr, 64); err == nil {
				return int(volFloat * 100), isMuted
			}
		}
	}

	if m := reVol.FindStringSubmatch(out); m != nil {
		if volFloat, err := strconv.ParseFloat(m[1], 64); err == nil {
			return int(volFloat * 100), isMuted
		}
	}

	return 100, isMuted
}

func setDefault(id int) error {
	return exec.Command("wpctl", "set-default", strconv.Itoa(id)).Run()
}

func toggleMute() error {
	return exec.Command("wpctl", "set-mute", "@DEFAULT_AUDIO_SINK@", "toggle").Run()
}

func setVolume(percent int) error {
	return exec.Command("wpctl", "set-volume", "@DEFAULT_AUDIO_SINK@", fmt.Sprintf("%d%%", percent)).Run()
}

func selectDevice(nodes []Node, deviceType string) error {
	var options []huh.Option[int]
	var selected int

	for _, node := range nodes {
		if node.Dir != deviceType {
			continue
		}

		label := node.Desc
		if node.Default {
			label = "● " + label
		} else {
			label = "  " + label
		}

		options = append(options, huh.NewOption(label, node.ID))
	}

	if len(options) == 0 {
		fmt.Println(errorStyle.Render(fmt.Sprintf("No %s devices found", deviceType)))
		return nil
	}

	form := huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[int]().
				Title(fmt.Sprintf("Select %s device:", deviceType)).
				Options(options...).
				Value(&selected),
		),
	).WithTheme(huh.ThemeCharm())

	if err := form.Run(); err != nil {
		return err
	}

	if err := setDefault(selected); err != nil {
		return err
	}

	var deviceName string
	for _, node := range nodes {
		if node.ID == selected {
			deviceName = node.Desc
			break
		}
	}

	fmt.Println(successStyle.Render(fmt.Sprintf("✓ Set default %s to: %s", deviceType, deviceName)))
	return nil
}

func volumeControl() error {
	vol, muted := currentVolume()

	fmt.Println(titleStyle.Render(" Volume Control "))

	status := fmt.Sprintf("Current volume: %s", volumeStyle.Render(fmt.Sprintf("%d%%", vol)))
	if muted {
		status += " " + errorStyle.Render("(MUTED)")
	}
	fmt.Println(status)

	var action string
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().
				Title("Volume action:").
				Options(
					huh.NewOption("Set specific volume", "set"),
					huh.NewOption("Increase by 10%", "up10"),
					huh.NewOption("Decrease by 10%", "down10"),
					huh.NewOption("Increase by 5%", "up5"),
					huh.NewOption("Decrease by 5%", "down5"),
					huh.NewOption("Toggle mute", "mute"),
				).
				Value(&action),
		),
	).WithTheme(huh.ThemeCharm())

	if err := form.Run(); err != nil {
		return err
	}

	switch action {
	case "set":
		var volStr string
		form := huh.NewForm(
			huh.NewGroup(
				huh.NewInput().
					Title("Enter volume (0-150):").
					Value(&volStr).
					Validate(func(v string) error {
						newVol, err := strconv.Atoi(v)
						if err != nil {
							return fmt.Errorf("please enter a number")
						}
						if newVol < 0 || newVol > 150 {
							return fmt.Errorf("volume must be between 0 and 150")
						}
						return nil
					}),
			),
		).WithTheme(huh.ThemeCharm())

		if err := form.Run(); err != nil {
			return err
		}

		newVol, _ := strconv.Atoi(volStr)
		if err := setVolume(newVol); err != nil {
			return err
		}
		fmt.Println(successStyle.Render(fmt.Sprintf("✓ Volume set to %d%%", newVol)))

	case "up10":
		newVol := min(vol+10, 150)
		if err := setVolume(newVol); err != nil {
			return err
		}
		fmt.Println(successStyle.Render(fmt.Sprintf("✓ Volume increased to %d%%", newVol)))

	case "down10":
		newVol := max(vol-10, 0)
		if err := setVolume(newVol); err != nil {
			return err
		}
		fmt.Println(successStyle.Render(fmt.Sprintf("✓ Volume decreased to %d%%", newVol)))

	case "up5":
		newVol := min(vol+5, 150)
		if err := setVolume(newVol); err != nil {
			return err
		}
		fmt.Println(successStyle.Render(fmt.Sprintf("✓ Volume increased to %d%%", newVol)))

	case "down5":
		newVol := max(vol-5, 0)
		if err := setVolume(newVol); err != nil {
			return err
		}
		fmt.Println(successStyle.Render(fmt.Sprintf("✓ Volume decreased to %d%%", newVol)))

	case "mute":
		if err := toggleMute(); err != nil {
			return err
		}
		if muted {
			fmt.Println(successStyle.Render("✓ Audio unmuted"))
		} else {
			fmt.Println(successStyle.Render("✓ Audio muted"))
		}
	}

	return nil
}

func listAll() error {
	nodes, err := listNodes()
	if err != nil {
		return err
	}

	vol, muted := currentVolume()

	fmt.Println(titleStyle.Render(" PipeWire Audio Status "))
	fmt.Println()

	status := fmt.Sprintf("Volume: %s", volumeStyle.Render(fmt.Sprintf("%d%%", vol)))
	if muted {
		status += " " + errorStyle.Render("(MUTED)")
	}
	fmt.Println(status)
	fmt.Println()

	fmt.Println(infoStyle.Render("Audio Outputs:"))
	for _, n := range nodes {
		if n.Dir == "output" {
			marker := "  "
			if n.Default {
				marker = successStyle.Render("● ")
			}
			fmt.Printf("%s%3d  %s\n", marker, n.ID, n.Desc)
		}
	}

	fmt.Println()

	fmt.Println(infoStyle.Render("Audio Inputs:"))
	for _, n := range nodes {
		if n.Dir == "input" {
			marker := "  "
			if n.Default {
				marker = successStyle.Render("● ")
			}
			fmt.Printf("%s%3d  %s\n", marker, n.ID, n.Desc)
		}
	}

	return nil
}

func interactiveMode() error {
	nodes, err := listNodes()
	if err != nil {
		return err
	}

	fmt.Println(titleStyle.Render(" PipeWire Audio Controller "))

	var action string
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().
				Title("What would you like to do?").
				Options(
					huh.NewOption("🔊 Select output device", "output"),
					huh.NewOption("🎤 Select input device", "input"),
					huh.NewOption("🔉 Volume control", "volume"),
					huh.NewOption("📋 List all devices", "list"),
					huh.NewOption("🔇 Toggle mute", "mute"),
				).
				Value(&action),
		),
	).WithTheme(huh.ThemeCharm())

	if err := form.Run(); err != nil {
		return err
	}

	switch action {
	case "output":
		return selectDevice(nodes, "output")
	case "input":
		return selectDevice(nodes, "input")
	case "volume":
		return volumeControl()
	case "list":
		return listAll()
	case "mute":
		if err := toggleMute(); err != nil {
			return err
		}
		_, muted := currentVolume()
		if muted {
			fmt.Println(successStyle.Render("✓ Audio muted"))
		} else {
			fmt.Println(successStyle.Render("✓ Audio unmuted"))
		}
	}

	return nil
}

func main() {
	output := pflag.StringP("output", "o", "", "set output device ID or use interactive picker")
	input := pflag.StringP("input", "i", "", "set input device ID or use interactive picker")
	volume := pflag.IntP("volume", "v", -1, "set volume (0-150) or use interactive control")
	mute := pflag.BoolP("mute", "m", false, "toggle mute")
	list := pflag.BoolP("list", "l", false, "list all devices")
	help := pflag.BoolP("help", "h", false, "show help")
	pflag.Parse()

	if *help {
		fmt.Println(titleStyle.Render(" PipeWire Audio Controller "))
		fmt.Println()
		fmt.Println("Usage:")
		fmt.Println("  audioctl [flags]")
		fmt.Println()
		fmt.Println("Flags:")
		pflag.PrintDefaults()
		fmt.Println()
		fmt.Println("Examples:")
		fmt.Println("  audioctl              # Interactive mode")
		fmt.Println("  audioctl -l           # List devices")
		fmt.Println("  audioctl -o           # Select output device")
		fmt.Println("  audioctl -o 45        # Set output device ID 45")
		fmt.Println("  audioctl -v           # Volume control")
		fmt.Println("  audioctl -v 75        # Set volume to 75%")
		fmt.Println("  audioctl -m           # Toggle mute")
		return
	}

	var err error

	switch {
	case *list:
		err = listAll()
	case *mute:
		err = toggleMute()
		if err == nil {
			_, muted := currentVolume()
			if muted {
				fmt.Println(successStyle.Render("✓ Audio muted"))
			} else {
				fmt.Println(successStyle.Render("✓ Audio unmuted"))
			}
		}
	case pflag.CommandLine.Changed("output"):
		nodes, nodeErr := listNodes()
		if nodeErr != nil {
			err = nodeErr
			break
		}
		if *output == "" {
			err = selectDevice(nodes, "output")
		} else {
			id, parseErr := strconv.Atoi(*output)
			if parseErr != nil {
				err = fmt.Errorf("invalid output ID: %s", *output)
				break
			}
			err = setDefault(id)
			if err == nil {
				fmt.Println(successStyle.Render(fmt.Sprintf("✓ Set default output to device ID %d", id)))
			}
		}
	case pflag.CommandLine.Changed("input"):
		nodes, nodeErr := listNodes()
		if nodeErr != nil {
			err = nodeErr
			break
		}
		if *input == "" {
			err = selectDevice(nodes, "input")
		} else {
			id, parseErr := strconv.Atoi(*input)
			if parseErr != nil {
				err = fmt.Errorf("invalid input ID: %s", *input)
				break
			}
			err = setDefault(id)
			if err == nil {
				fmt.Println(successStyle.Render(fmt.Sprintf("✓ Set default input to device ID %d", id)))
			}
		}
	case pflag.CommandLine.Changed("volume"):
		if *volume == -1 {
			err = volumeControl()
		} else {
			if *volume < 0 || *volume > 150 {
				err = fmt.Errorf("volume must be between 0 and 150")
				break
			}
			err = setVolume(*volume)
			if err == nil {
				fmt.Println(successStyle.Render(fmt.Sprintf("✓ Volume set to %d%%", *volume)))
			}
		}
	default:
		err = interactiveMode()
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "%s %v\n", errorStyle.Render("Error:"), err)
		os.Exit(1)
	}
}
