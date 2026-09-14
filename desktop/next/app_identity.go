package main

import "reasonix/internal/appidentity"

// Studio must not share the Reasonix desktop AppUserModelID. Explorer resolves
// a taskbar group's icon through that identity; sharing it made the Studio
// window and its image viewers inherit the other application's blue icon.
const reasonixStudioAppUserModelID = appidentity.StudioAppUserModelID
