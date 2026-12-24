/*
Copyright Coraza Kubernetes Operator contributors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package framework

import (
	"maps"
	"testing"

	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
	gatewayfake "sigs.k8s.io/gateway-api/pkg/client/clientset/versioned/fake"
)

func TestBuildBackendNetworkPolicy(t *testing.T) {
	netpol := buildBackendNetworkPolicy("openshift-ingress", "root-gateway-abc123")

	if netpol.Namespace != "openshift-ingress" {
		t.Errorf("namespace = %q, want %q", netpol.Namespace, "openshift-ingress")
	}
	if netpol.Name != "root-gateway-abc123" {
		t.Errorf("name = %q, want %q", netpol.Name, "root-gateway-abc123")
	}
	if got, want := netpol.Spec.PodSelector.MatchLabels, map[string]string{"app": "root-gateway-abc123"}; !maps.Equal(got, want) {
		t.Errorf("pod selector = %v, want %v", got, want)
	}
	if len(netpol.Spec.PolicyTypes) != 1 || netpol.Spec.PolicyTypes[0] != networkingv1.PolicyTypeIngress {
		t.Errorf("policy types = %v, want [Ingress]", netpol.Spec.PolicyTypes)
	}
	// An empty rule allows all sources, which is required because the Gateway
	// may reach the backend from any pod IP and direct port-forwards originate
	// from the node.
	if len(netpol.Spec.Ingress) != 1 {
		t.Fatalf("ingress rules = %d, want 1", len(netpol.Spec.Ingress))
	}
	if len(netpol.Spec.Ingress[0].From) != 0 || len(netpol.Spec.Ingress[0].Ports) != 0 {
		t.Errorf("ingress rule should allow all sources and ports, got %+v", netpol.Spec.Ingress[0])
	}
}

func TestOwnsNamespace(t *testing.T) {
	s := &Scenario{namespaces: []string{"owned-a", "owned-b"}}

	for _, ns := range []string{"owned-a", "owned-b"} {
		if !s.ownsNamespace(ns) {
			t.Errorf("ownsNamespace(%q) = false, want true", ns)
		}
	}
	if s.ownsNamespace("openshift-ingress") {
		t.Error("ownsNamespace(shared) = true, want false")
	}
}

func TestShouldCreateBackendNetworkPolicy(t *testing.T) {
	s := &Scenario{namespaces: []string{"owned"}}

	if s.shouldCreateBackendNetworkPolicy("owned") {
		t.Error("scenario-owned namespace should not need a backend NetworkPolicy")
	}
	if !s.shouldCreateBackendNetworkPolicy("openshift-ingress") {
		t.Error("shared namespace should get a backend NetworkPolicy")
	}
}

func TestCreateGatewayServiceAccountPlacement(t *testing.T) {
	newScenario := func(t *testing.T, ownedNamespaces ...string) (*Scenario, *fake.Clientset) {
		t.Helper()
		kubeClient := fake.NewSimpleClientset()
		return &Scenario{
			T: t,
			F: &Framework{
				KubeClient:       kubeClient,
				GatewayAPIClient: gatewayfake.NewSimpleClientset(),
			},
			namespaces: ownedNamespaces,
		}, kubeClient
	}

	t.Run("scenario-owned namespace pre-creates the ServiceAccount", func(t *testing.T) {
		s, kubeClient := newScenario(t, "test-ns")
		s.CreateGatewayWithClass("test-ns", "gw", "istio")

		if _, err := kubeClient.CoreV1().ServiceAccounts("test-ns").Get(
			t.Context(), "gw-istio", metav1.GetOptions{},
		); err != nil {
			t.Fatalf("expected pre-created ServiceAccount: %v", err)
		}
	})

	t.Run("shared namespace leaves the ServiceAccount to the Gateway controller", func(t *testing.T) {
		s, kubeClient := newScenario(t)
		s.CreateGatewayWithClass("openshift-ingress", "gw", "openshift-default")

		accounts, err := kubeClient.CoreV1().ServiceAccounts("openshift-ingress").List(
			t.Context(), metav1.ListOptions{},
		)
		if err != nil {
			t.Fatalf("list ServiceAccounts: %v", err)
		}
		if len(accounts.Items) != 0 {
			t.Fatalf("expected no ServiceAccount in shared namespace, got %d", len(accounts.Items))
		}
	})
}
