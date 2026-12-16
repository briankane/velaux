"bs-hints": {
	type: "component"
	annotations: "definition.oam.dev/alias": "Hints"
	description: "Uses every form hint, so the Backstage form can be checked against VelaUX's field for field."
	attributes: workload: definition: {
		apiVersion: "apps/v1"
		kind:       "Deployment"
	}
}
template: {
	output: {
		apiVersion: "apps/v1"
		kind:       "Deployment"
		spec: {
			selector: matchLabels: app: context.name
			template: {
				metadata: labels: app: context.name
				spec: containers: [{name: context.name, image: parameter.image}]
			}
		}
	}
	parameter: {
		// +usage=The container image, such as nginx:1.27
		// +ui:label=Container Image
		// +ui:placeholder=nginx:1.27
		// +ui:order=0
		image: string
		// +usage=How many to run
		replicas: *1 | int & >=1 & <=10
		// +usage=Where it runs
		// +ui:optionLabel=web:Web Service
		// +ui:optionLabel=job:Batch Job
		mode: *"web" | "job"
		// +usage=The port it listens on, with mode web
		// +ui:showWhen=mode == "web"
		port?: int
		// +usage=How often it runs, with mode job
		// +ui:type=Cron
		// +ui:showWhen=mode in ["job"]
		schedule?: string
		// +usage=Shown once a port is set
		// +ui:showWhen=port != null
		portName?: string
		// +usage=Shown unless debug is on: a negation, so always shown here
		// +ui:showWhen=!debug
		quiet?: bool
		// +usage=Turn on debug logging
		// +ui:type=Switch
		debug: *false | bool
		if mode == "job" {
			// +usage=Retries for a failed run
			backoffLimit: *3 | int
		}
		// +usage=CPU for the container
		// +ui:type=CPU
		cpu?: string & =~"^[0-9]+(\\.[0-9]+)?m?$" | number
		// +usage=Memory for the container
		// +ui:type=Memory
		memory?: =~"^[0-9]+(\\.[0-9]+)?([KMGTPE]i|[kMGTPE])?$"
		// +usage=A note for the team
		// +ui:type=TextArea
		notes?: string
		// +usage=Arguments for the command
		args?: [...string]
		// +usage=Ports to probe
		probePorts?: [...int]
		// +usage=Labels on the pods
		podLabels?: [string]: string
		// +usage=Environment variables
		// +ui:format=table
		// +ui:rowKey=name
		env?: [...{
			// +usage=The variable's name
			name: string
			// +usage=Its value
			// +ui:colSpan=12
			value?: string
		}]
		// +usage=A Secret the app reads its key from
		// +ui:type=SecretSelect
		keySecret?: string
		// +usage=The base image
		// +ui:type=ImageInput
		baseImage?: string
		// +usage=How long to wait
		// +ui:type=Duration
		// +ui:suggest=30s,1m,5m
		timeout?: string
		// +usage=A widget this VelaUX doesn't know
		// +ui:type=Sparkles
		sparkle?: string
		// +usage=The cluster to run on
		// +ui:optionsFrom=clusters
		cluster?: string
		// +usage=The env it belongs to
		// +ui:optionsFrom=envs
		env2?: string
		// +usage=A database Config
		// +ui:optionsFrom=configs:postgres
		database?: string
		// +usage=A chart version
		// +ui:optionsFrom=chart:https://charts.example.com
		chartVersion?: string
		// +usage=Metrics through Prometheus
		// +ui:requiresAddon=prometheus-server
		metrics?: bool
		// +usage=How it is exposed
		// +ui:requiresAddon=LoadBalancer:metallb
		exposeType: *"ClusterIP" | "NodePort" | "LoadBalancer"
		// +usage=The admin password
		// +ui:generate=password
		adminPassword?: string
		// +usage=An API token
		// +ui:type=Password
		token?: string
		// +usage=Extra values, as YAML
		// +ui:type=YAML
		extra?: {...}
		// +usage=Anything at all
		anything?: _
		// +usage=Another component this one waits for
		// +ui:type=ComponentSelect
		after?: string
		// +usage=Kept from an older version
		// +ui:hidden
		legacy: *"" | string
		// +usage=The name of the volume, written once
		// +immutable
		volumeName?: string
		// +usage=The service's address
		// +ui:docs=https://kubevela.io/docs
		// +ui:error=an http or https URL
		url?: =~"^https?://"
		// +usage=How the app stores data
		// +ui:oneOf
		storage?: {
			// +usage=A volume claim
			// +ui:label=Claim
			claimName: string
		} | {
			// +usage=A host path
			// +ui:label=Host Path
			// +ui:advanced
			path: string
		}
		// +usage=The probe
		probe?: {
			// +usage=Path to probe
			path: *"/healthz" | string
			// +usage=Seconds between probes
			// +ui:advanced
			period?: int
		}
		// +usage=Tuning knobs
		// +ui:section=Tuning
		tuning?: {
			// +usage=Worker threads
			threads?: int
		}
		// +usage=Concurrency
		// +ui:section=Tuning
		concurrency?: int
		// +usage=A rarely needed flag
		// +ui:advanced
		rare?: bool
		// +usage=Sizing, in cores or a quantity
		size?: string | number
	}
}
