/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package utils

import (
	"sort"
	"strconv"
	"strings"
)

type parsedVersion struct {
	Major int
	Minor int
	Patch int
}

func parseVersion(version string) *parsedVersion {
	clean := version
	if clean != "" {
		switch clean[0] {
		case '^', '~':
			clean = clean[1:]
		}
	}

	parts := strings.Split(clean, ".")
	if len(parts) != 3 {
		return nil
	}

	values := make([]int, 0, len(parts))
	for _, part := range parts {
		value, err := strconv.Atoi(part)
		if err != nil {
			return nil
		}
		values = append(values, value)
	}

	return &parsedVersion{
		Major: values[0],
		Minor: values[1],
		Patch: values[2],
	}
}

func satisfiesVersion(version string, versionRange string) bool {
	parsedVersionValue := parseVersion(version)
	parsedRangeValue := parseVersion(versionRange)
	if parsedVersionValue == nil || parsedRangeValue == nil {
		return false
	}
	if versionRange == version {
		return true
	}

	if strings.HasPrefix(versionRange, "^") {
		if parsedRangeValue.Major == 0 {
			if parsedRangeValue.Minor == 0 {
				return parsedVersionValue.Major == 0 &&
					parsedVersionValue.Minor == 0 &&
					parsedVersionValue.Patch == parsedRangeValue.Patch
			}

			return parsedVersionValue.Major == 0 &&
				parsedVersionValue.Minor == parsedRangeValue.Minor &&
				parsedVersionValue.Patch >= parsedRangeValue.Patch
		}

		return parsedVersionValue.Major == parsedRangeValue.Major &&
			(parsedVersionValue.Minor > parsedRangeValue.Minor ||
				(parsedVersionValue.Minor == parsedRangeValue.Minor &&
					parsedVersionValue.Patch >= parsedRangeValue.Patch))
	}

	if strings.HasPrefix(versionRange, "~") {
		return parsedVersionValue.Major == parsedRangeValue.Major &&
			parsedVersionValue.Minor == parsedRangeValue.Minor &&
			parsedVersionValue.Patch >= parsedRangeValue.Patch
	}

	return parsedVersionValue.Major == parsedRangeValue.Major &&
		parsedVersionValue.Minor == parsedRangeValue.Minor &&
		parsedVersionValue.Patch == parsedRangeValue.Patch
}

type ExtensionMeta struct {
	Name         string            `json:"name"`
	Version      string            `json:"version"`
	Dependencies map[string]string `json:"dependencies,omitempty"`
}

type DependencyIssue struct {
	Type             string  `json:"type"`
	ExtensionName    string  `json:"extensionName"`
	DependencyName   string  `json:"dependencyName"`
	RequiredVersion  *string `json:"requiredVersion,omitempty"`
	InstalledVersion *string `json:"installedVersion,omitempty"`
	Message          string  `json:"message"`
}

type DependencyValidationResult struct {
	Valid     bool              `json:"valid"`
	Issues    []DependencyIssue `json:"issues"`
	LoadOrder []string          `json:"loadOrder"`
}

func detectCircularDependencies(
	graph map[string][]string,
	start string,
	visited map[string]struct{},
	currentPath map[string]struct{},
) *[2]string {
	visited[start] = struct{}{}
	currentPath[start] = struct{}{}

	dependencies := graph[start]
	for _, dependency := range dependencies {
		if _, ok := visited[dependency]; !ok {
			cycle := detectCircularDependencies(graph, dependency, visited, currentPath)
			if cycle != nil {
				return cycle
			}
		} else if _, ok := currentPath[dependency]; ok {
			return &[2]string{dependency, start}
		}
	}

	delete(currentPath, start)
	return nil
}

func topologicalSort(graph map[string][]string, nodes []string) []string {
	visited := make(map[string]struct{}, len(nodes))
	result := make([]string, 0, len(nodes))

	var visit func(node string)
	visit = func(node string) {
		if _, ok := visited[node]; ok {
			return
		}

		visited[node] = struct{}{}
		for _, dependency := range graph[node] {
			visit(dependency)
		}
		result = append(result, node)
	}

	for _, node := range nodes {
		visit(node)
	}

	return result
}

func ValidateDependencies(extensions []ExtensionMeta) DependencyValidationResult {
	issues := make([]DependencyIssue, 0)
	extensionMap := make(map[string]ExtensionMeta, len(extensions))
	dependencyGraph := make(map[string][]string, len(extensions))

	for _, extension := range extensions {
		extensionMap[extension.Name] = extension
		dependencyGraph[extension.Name] = make([]string, 0)

		for _, dependencyName := range sortedDependencyNames(extension.Dependencies) {
			dependencyGraph[extension.Name] = append(dependencyGraph[extension.Name], dependencyName)
		}
	}

	for _, extension := range extensions {
		if len(extension.Dependencies) == 0 {
			continue
		}

		for _, dependencyName := range sortedDependencyNames(extension.Dependencies) {
			requiredVersion := extension.Dependencies[dependencyName]
			dependency, ok := extensionMap[dependencyName]
			if !ok {
				requiredVersionValue := requiredVersion
				issues = append(issues, DependencyIssue{
					Type:            "missing",
					ExtensionName:   extension.Name,
					DependencyName:  dependencyName,
					RequiredVersion: &requiredVersionValue,
					Message:         `Extension "` + extension.Name + `" requires "` + dependencyName + `@` + requiredVersion + `" which is not installed`,
				})
				continue
			}

			installedVersion := dependency.Version
			if !satisfiesVersion(installedVersion, requiredVersion) {
				requiredVersionValue := requiredVersion
				installedVersionValue := installedVersion
				issues = append(issues, DependencyIssue{
					Type:             "version_mismatch",
					ExtensionName:    extension.Name,
					DependencyName:   dependencyName,
					RequiredVersion:  &requiredVersionValue,
					InstalledVersion: &installedVersionValue,
					Message:          `Extension "` + extension.Name + `" requires "` + dependencyName + `@` + requiredVersion + `" but version ` + installedVersion + ` is installed`,
				})
			}
		}
	}

	visited := make(map[string]struct{}, len(extensions))
	for _, extension := range extensions {
		if _, ok := visited[extension.Name]; ok {
			continue
		}

		cycle := detectCircularDependencies(
			dependencyGraph,
			extension.Name,
			visited,
			make(map[string]struct{}),
		)
		if cycle != nil {
			issues = append(issues, DependencyIssue{
				Type:           "circular",
				ExtensionName:  cycle[1],
				DependencyName: cycle[0],
				Message:        "Circular dependency detected: " + cycle[0] + " -> " + cycle[1],
			})
		}
	}

	nodeNames := make([]string, 0, len(extensions))
	for _, extension := range extensions {
		nodeNames = append(nodeNames, extension.Name)
	}

	loadOrder := topologicalSort(dependencyGraph, nodeNames)
	return DependencyValidationResult{
		Valid:     len(issues) == 0,
		Issues:    issues,
		LoadOrder: loadOrder,
	}
}

func SortByDependencyOrder(extensions []ExtensionMeta, loadOrder []string) []ExtensionMeta {
	orderMap := make(map[string]int, len(loadOrder))
	for index, name := range loadOrder {
		orderMap[name] = index
	}

	sortedExtensions := make([]ExtensionMeta, len(extensions))
	copy(sortedExtensions, extensions)

	fallbackOrder := len(loadOrder) + len(extensions) + 1
	sort.SliceStable(sortedExtensions, func(left int, right int) bool {
		orderLeft, ok := orderMap[sortedExtensions[left].Name]
		if !ok {
			orderLeft = fallbackOrder
		}

		orderRight, ok := orderMap[sortedExtensions[right].Name]
		if !ok {
			orderRight = fallbackOrder
		}

		return orderLeft < orderRight
	})

	return sortedExtensions
}

func sortedDependencyNames(dependencies map[string]string) []string {
	if len(dependencies) == 0 {
		return nil
	}

	names := make([]string, 0, len(dependencies))
	for name := range dependencies {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
