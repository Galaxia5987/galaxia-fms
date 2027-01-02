package fieldctl

import (
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"os"
	"path/filepath"
	"testing"
)

func TestOldProfileGetsDevicesPort(t *testing.T) {
	path := filepath.Join(t.TempDir(), "galaxia-field.yaml")
	old := DefaultProfile()
	delete(old.Switch.Ports, "devices")
	for _, mode := range old.Modes {
		delete(mode.Switch.Ports, "devices")
	}
	old.SetPath(path)
	if err := old.Save(); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadProfile(path)
	if err != nil {
		t.Fatal(err)
	}
	// The devices port joins the field network, which an old profile's ProCurve became a 1700's VLAN 1 for.
	if loaded.Switch.Ports["devices"] != 9 || loaded.Modes["fms"].Switch.Ports["devices"].Untagged != 1 {
		t.Errorf("the devices port was not added: %v", loaded.Switch.Ports)
	}
}

func TestOldProfileBecomesHP1700(t *testing.T) {
	path := filepath.Join(t.TempDir(), "galaxia-field.yaml")
	old := DefaultProfile()
	old.SetPath(path)
	if err := old.Save(); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadProfile(path)
	if err != nil {
		t.Fatal(err)
	}
	assert.Equal(t, "hp1700", loaded.Switch.Driver)
	assert.Equal(t, "HP ProCurve 1700-24", loaded.Switch.Model)
	assert.Equal(t, "10.0.100.3", loaded.Switch.Address)
	fms := loaded.Modes["fms"].Switch.Ports
	assert.Equal(t, PortVlans{Untagged: 1, Tagged: []int{10, 20, 30, 40, 50, 60}}, fms["ap"])
	assert.Equal(t, PortVlans{Untagged: 1}, fms["fms"])
	assert.Equal(t, PortVlans{Untagged: 10}, fms["red1"])
	assert.Equal(t, PortVlans{Untagged: 1}, loaded.Modes["normal"].Switch.Ports["red1"])
	assert.NotContains(t, loaded.Modes["fms"].Address.Extra, "192.168.2.5/255.255.255.0")
	assert.Nil(t, loaded.Validate())
	// Once is enough: a profile someone changed afterwards is left alone.
	again, _ := LoadProfile(path)
	assert.False(t, again.UseHP1700())
	// The FMS computer must stay in VLAN 1 to reach the switch.
	again.Modes["fms"].Switch.Ports["fms"] = PortVlans{Untagged: 100}
	assert.Contains(t, again.Validate().Error(), "must be in VLAN 1")
}

func TestDriverStationModeSharesFmsRadio(t *testing.T) {
	path := filepath.Join(t.TempDir(), "galaxia-field.yaml")
	// A profile from v1.1.x: the driver station mode has its own radio, with a file chosen only there.
	old := DefaultProfile()
	old.Modes["fms-ds"].RadioFrom = ""
	old.Modes["fms-ds"].Radio.Firmware = "firmware/practice.img.enc"
	old.Modes["fms-ds"].Radio.Checksum = "abc"
	old.SetPath(path)
	assert.Nil(t, old.Save())

	loaded, err := LoadProfile(path)
	assert.Nil(t, err)
	assert.Equal(t, "fms", loaded.Modes["fms-ds"].RadioFrom)
	assert.Equal(t, "firmware/practice.img.enc", loaded.Modes["fms"].Radio.Firmware)
	assert.Equal(t, "abc", loaded.Modes["fms"].Radio.Checksum)
	assert.Equal(t, loaded.Modes["fms"].Radio, loaded.Modes["fms-ds"].Radio)
	assert.Equal(t, "fms", loaded.RadioOwner("fms-ds"))
	assert.Equal(t, "normal", loaded.RadioOwner("normal"))

	// A change to FMS mode's radio reaches the shared mode once the profile is checked.
	loaded.Modes["fms"].Radio.Address = "10.0.100.9"
	assert.Nil(t, loaded.Validate())
	assert.Equal(t, "10.0.100.9", loaded.Modes["fms-ds"].Radio.Address)

	loaded.Modes["normal"].RadioFrom = "fms-ds"
	assert.ErrorContains(t, loaded.Validate(), "shares its own radio")
	loaded.Modes["normal"].RadioFrom = "nope"
	assert.ErrorContains(t, loaded.Validate(), "is not another mode")
}

func TestValidateTheRadiosTeamNetwork(t *testing.T) {
	profile := DefaultProfile()
	profile.RobotRadio.TeamNumber = 5987
	assert.Nil(t, profile.Validate())
	profile.RobotRadio.TeamNumber = 0 // an emptied number field on the Radio tab
	assert.Nil(t, profile.Validate(), "a profile on disk still loads")
	assert.ErrorContains(t, profile.ValidateEdit(), "enter the robot's team number on the Radio tab")
	profile.RobotRadio.TeamNumber = 5987
	profile.RobotRadio.WpaKey6 = "short"
	assert.ErrorContains(t, profile.ValidateEdit(), "6 GHz key must be 8 to 16 letters and digits")
	profile.RobotRadio.WpaKey6 = "longEnough"
	assert.Nil(t, profile.ValidateEdit())
	assert.Equal(t, "longEnough", profile.Modes["normal"].Radio.TeamAccessPoint.WpaKey6)
}

func TestAnOldProfileKeepsNormalModesTeamForTheRobot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "galaxia-field.yaml")
	profile := DefaultProfile()
	profile.RobotRadio = RobotRadioSettings{}
	profile.Modes["normal"].Radio.TeamAccessPoint = &TeamAccessPoint{TeamNumber: 1690, WpaKey6: "oldKey1690"}
	profile.SetPath(path)
	assert.Nil(t, profile.Save())
	loaded, err := LoadProfile(path)
	assert.Nil(t, err)
	assert.Equal(t, RobotRadioSettings{TeamNumber: 1690, WpaKey6: "oldKey1690"}, loaded.RobotRadio)
}

func TestTheSimulatedFieldKeepsItsOwnState(t *testing.T) {
	dir := t.TempDir()
	real, simulated := DefaultProfile(), DefaultProfile()
	real.SetPath(filepath.Join(dir, "galaxia-field.yaml"))
	simulated.SetPath(filepath.Join(dir, "galaxia-field-simulated.yaml"))
	assert.Equal(t, filepath.Join(dir, "galaxia-field.state"), real.statePath())
	assert.Equal(t, filepath.Join(dir, "galaxia-field-simulated.state"), simulated.statePath())
}

func TestTwoJobsCannotShareASwitchPort(t *testing.T) {
	profile := DefaultProfile()
	assert.Nil(t, profile.ValidateEdit())
	profile.Switch.Ports["blue1"] = 7 // a typo on Setup → Switch ports: the radio's port
	assert.Nil(t, profile.Validate(), "a profile on disk still loads")
	assert.ErrorContains(t, profile.ValidateEdit(), "switch port 7 is given to both Field radio and Blue 1 driver station")
	profile.Switch.Ports["blue1"] = -4
	assert.ErrorContains(t, profile.ValidateEdit(), "switch port -4 for Blue 1 driver station is not a port number")
	profile.Switch.Ports["blue1"] = 4
	assert.Nil(t, profile.ValidateEdit())
}

func TestANewFieldHasNobodysTeamOrWifi(t *testing.T) {
	path := filepath.Join(t.TempDir(), "galaxia-field.yaml")
	_, err := LoadProfile(path)
	require.Nil(t, err)
	profile, err := LoadProfile(path)
	require.Nil(t, err)
	assert.Zero(t, profile.RobotRadio.TeamNumber)
	assert.Zero(t, profile.Modes["normal"].Radio.TeamAccessPoint.TeamNumber)
	assert.Equal(t, &WifiSettings{}, profile.DevicesWifi)
	for _, step := range InternetSteps(profile) {
		assert.NotContains(t, step, "galaxia-devices")
	}

	// The first-run guide saves each page, the field's name before the team number.
	assert.Nil(t, profile.ValidateEdit())
	profile.RobotRadio.WpaKey6 = "goodKey123"
	assert.ErrorContains(t, profile.ValidateEdit(), "enter the robot's team number")
	profile.RobotRadio.TeamNumber = 1690
	assert.Nil(t, profile.ValidateEdit())

	// Choosing another switch keeps the VLAN that a new switch has all its ports in, also after a restart.
	profile.Switch.Driver, profile.Switch.Model = "procurve", oldDefaultSwitchModel
	require.Nil(t, profile.Save())
	profile, err = LoadProfile(path)
	require.Nil(t, err)
	assert.Equal(t, "procurve", profile.Switch.Driver)
	assert.Contains(t, ProCurveCommands(profile, "normal"), "vlan 1")
	assert.NotContains(t, ProCurveCommands(profile, "fms"), "vlan 100")
}

func TestNormalModeAsksForTheTeamNumber(t *testing.T) {
	controller, _ := simulatedController(t, "fms")
	controller.Profile.RobotRadio = RobotRadioSettings{}
	controller.Profile.Modes["normal"].Radio.TeamAccessPoint = &TeamAccessPoint{}
	controller.Refresh(t.Context())
	require.Nil(t, controller.Start("normal"))
	change := waitForChange(t, controller)
	assert.Equal(t, "failed", change.State)
	for _, step := range change.Steps {
		if step.Id == "radio-config" {
			assert.Equal(t, StepFailed, step.State)
			assert.Contains(t, step.Error, "no team number is saved")
		}
	}
}

// A profile saved before the devices' Wi-Fi could be named goes on showing what the app always said, with its team.
func TestAProfileFromBeforeShowsTheSameWifi(t *testing.T) {
	path := filepath.Join(t.TempDir(), "galaxia-field.yaml")
	old := DefaultProfile()
	old.UseHP1700()
	old.RobotRadio.TeamNumber, old.DevicesWifi = 5987, nil
	old.SetPath(path)
	require.Nil(t, old.Save())
	before, _ := os.ReadFile(path)
	require.NotContains(t, string(before), "devices_wifi")
	loaded, err := LoadProfile(path)
	require.Nil(t, err)
	assert.Equal(t, &WifiSettings{Name: "galaxia-devices", Password: "galaxia-field"}, loaded.DevicesWifi)
	assert.Equal(t, 5987, loaded.Modes["normal"].Radio.TeamAccessPoint.TeamNumber)
	after, _ := os.ReadFile(path)
	assert.Equal(t, string(before), string(after), "loading it writes nothing")

	// Its backup, without the Wi-Fi, leaves the name this field has.
	backup, err := loaded.Backup(false)
	require.Nil(t, err)
	assert.Equal(t, "galaxia-field", backup.Secrets["devices_wifi/password"])
	own := DefaultProfile()
	own.DevicesWifi = &WifiSettings{Name: "Our field", Password: "ourPassword"}
	restored, err := own.FromBackup(&ProfileBackup{Profile: string(before)}, false)
	require.Nil(t, err)
	assert.Equal(t, own.DevicesWifi, restored.DevicesWifi)
}
