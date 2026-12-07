package postgres

import (
	"strings"
)

func defaultWorkoutPreviewImage(typeActivity string) string {
	activity := strings.ToLower(strings.TrimSpace(typeActivity))

	switch activity {
	case "run", "running":
		return "/assets/workouts/running.jpg"
	case "trail_run", "trail":
		return "/assets/workouts/trail.jpg"
	case "bike", "cycling":
		return "/assets/workouts/cycling.jpg"
	case "swim", "swimming":
		return "/assets/workouts/swimming.jpg"
	default:
		return "/assets/workouts/default.jpg"
	}
}
