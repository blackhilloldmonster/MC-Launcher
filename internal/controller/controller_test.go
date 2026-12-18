package controller

import "testing"

func TestParseControllers(t *testing.T) {
	data := []byte(`{"SPUSBDataType":[{"_name":"USB 3.1 Bus","_items":[{"_name":"Xbox Wireless Controller","battery_level":"85%"}]}],"SPBluetoothDataType":[{"device_title":[{"_name":"DualSense Wireless Controller","battery_level":"70%"}]}]}`)
	devices, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) != 2 {
		t.Fatalf("devices = %+v", devices)
	}
	byName := map[string]Device{}
	for _, device := range devices {
		byName[device.Name] = device
	}
	if byName["Xbox Wireless Controller"].Battery != "85%" || byName["DualSense Wireless Controller"].Battery != "70%" {
		t.Fatalf("devices = %+v", devices)
	}
}

func TestParseIgnoresHostControllers(t *testing.T) {
	data := []byte(`{"SPUSBDataType":[{"_name":"USB 3.1 Bus Controller"}]}`)
	devices, err := Parse(data)
	if err != nil || len(devices) != 0 {
		t.Fatalf("devices = %+v, err = %v", devices, err)
	}
}
