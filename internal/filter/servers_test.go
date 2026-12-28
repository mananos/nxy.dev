package filter

import (
	"path/filepath"
	"testing"
)

func TestServers(t *testing.T) {
	dir := t.TempDir()
	nothing := func(string) (bool, bool) { return false, false }
	risks := func(command string) Risk { return Risks(command, filepath.Clean(dir), nothing) }

	check := func(server bool, harm HarmKind, commands ...string) {
		t.Helper()
		for _, command := range commands {
			if r := risks(command); r.Server != server || r.Harm != harm {
				t.Errorf("Risks(%q): server %v harm %q, want server %v harm %q", command, r.Server, r.Harm, server, harm)
			}
		}
	}

	// what changes a server
	check(true, "",
		"terraform apply", "terraform -chdir=infra apply -auto-approve", "tofu apply", "terraform import a.b id",
		"terraform state rm a.b", "terragrunt run-all apply",
		"pulumi up", "pulumi -C infra up --yes", "pulumi --stack prod import x y z",
		"kubectl apply -f x.yaml", "kubectl -n prod apply -f x.yaml", "kubectl --context prod --namespace web rollout restart deploy/a",
		"kubectl --request-timeout 5s apply -f x", "kubectl scale --replicas=3 deploy/a", "kubectl patch pod a -p x",
		"kubectl set image deploy/a a=b", "kubectl create ns x", "kubectl drain node", "kubectl exec pod -- touch /x",
		"helm install a b", "helm -n prod upgrade --install a b", "helm --kube-context prod rollback a 1",
		"docker push x", "podman push x", "docker --context prod push x", "docker image push x", "docker compose -f c.yml push",
		"docker-compose push", "docker buildx build --push .", "docker build -f Dockerfile --push -t x .", "docker stack deploy -c c.yml a",
		"cdk deploy", "cdk --profile p deploy --all", "serverless deploy", "sls deploy --stage prod", "sam deploy",
		"vercel", "vercel --prod", "vercel deploy", "netlify deploy --prod", "fly deploy", "flyctl deploy",
		"wrangler deploy", "wrangler pages deploy dist", "firebase deploy", "gcloud run deploy a", "gcloud --project p app deploy",
		"az webapp up", "railway up", "supabase db push",
		"ansible-playbook site.yml", "aws s3 cp a.txt s3://b/a", "aws --profile p s3 sync dist s3://b", "aws s3 mv a s3://b/a",
		"aws cloudformation deploy --stack-name a", "aws lambda update-function-code --function-name f",
		"gh release create v1", "gh -R o/r release create v1", "gh release upload v1 x.zip",
		// behind what runs a program
		"npx cdk deploy", "npx -y vercel@latest --prod", "bunx wrangler deploy", "pnpm exec serverless deploy", "pnpm dlx vercel deploy",
		"yarn cdk deploy", "npm exec -- cdk deploy",
		// inside other commands
		"sudo terraform apply", "bash -c 'kubectl apply -f x'", "make && helm upgrade a b", "ls; docker push x", "echo $(terraform apply)",
		"rtk proxy kubectl apply -f x", "find . -name x -exec kubectl apply -f {} ;", `powershell -c "terraform apply"`, "cmd /c docker push x",
		// a subcommand that comes from a variable
		"terraform $ACTION", "kubectl $VERB pod a", "helm $(cat x) a", "docker $CMD x", "gh release $X v1",
		// a command in another machine
		"ssh host 'systemctl restart nginx'", "ssh user@host ./deploy.sh", "ssh -i k -p 22 host docker restart a", "ssh host 'cat x >> y'",
		"ssh host 'cat x | tee -a y'", "ssh host 'echo $(reboot)'", "ssh host bash <<EOF\napt upgrade\nEOF", "ssh host <<EOF\nsystemctl stop a\nEOF",
		"cat x.sh | ssh host", "ssh host 'find /srv -exec touch {} +'", "ssh host kubectl apply -f x",
		"scp a.txt host:/srv", "scp -P 22 -r dist user@host:", "rsync -a dist/ host:/var/www", "rsync -a dist/ rsync://host/mod",
		// --version with a value is of what is deployed
		"helm upgrade api ./chart --version 1.4.0 -n prod", "helm upgrade x y --version 1.0", "eb deploy --version v2",
		// gh api that writes
		"gh api -X POST repos/o/r/issues", "gh api --method=PATCH repos/o/r", "gh api repos/o/r/issues -f title=x",
		"gh api repos/o/r --input body.json",
	)

	// what deletes in a server, asked every time
	check(true, Deletes,
		"terraform destroy", "terraform -chdir=infra destroy -auto-approve", "tofu apply -destroy", "terragrunt run-all destroy",
		"pulumi destroy", "pulumi -s prod destroy --yes",
		"kubectl delete pod a", "kubectl -n prod delete -f x.yaml", "kubectl delete pod a --dry-run=none",
		"helm uninstall a", "helm -n prod delete a", "cdk destroy", "npx cdk destroy", "pnpm exec cdk destroy --force",
		"serverless remove", "vercel remove a", "wrangler delete", "fly apps destroy a", "gcloud compute instances delete a",
		"aws cloudformation delete-stack --stack-name a", "aws ec2 terminate-instances --instance-ids x",
		"sudo kubectl delete ns a", "bash -c 'helm uninstall a'", "ls && terraform destroy",
		"ssh host 'rm -rf /srv'", "ssh host kubectl delete pod a",
		"aws s3 rm s3://b/x", "aws s3 sync --delete dist s3://b",
		"gh api -X DELETE repos/org/repo", "gh api repos/o/r --method delete", "gh api -XDELETE repos/o/r",
	)

	// what only reads, and what is not of a server
	check(false, "",
		"terraform plan", "terraform plan -destroy", "terraform -chdir=infra plan", "terraform init", "terraform validate",
		"terraform show", "terraform output", "terraform state list", "terraform apply -help", "terraform destroy --help",
		"pulumi preview", "pulumi stack ls", "pulumi up --help",
		"kubectl get pods", "kubectl -n prod get pods", "kubectl describe pod a", "kubectl logs -f a", "kubectl diff -f x",
		"kubectl apply -f x --dry-run=client", "kubectl delete pod a --dry-run=client", "kubectl delete pod a --dry-run",
		"kubectl rollout status deploy/a", "kubectl config get-contexts", "kubectl -n $NS get pods", "kubectl exec pod -- ls /",
		"helm list", "helm status a", "helm template a b", "helm get values a", "helm upgrade a b --dry-run", "helm uninstall a --dry-run",
		"docker ps", "docker build -t x .", "docker pull x", "docker run --rm img push", "docker compose up -d", "docker logs -f a",
		"cdk diff", "cdk synth", "cdk list", "serverless info", "sls logs -f a",
		"vercel ls", "vercel logs a", "vercel dev", "vercel build", "vercel env pull", "vercel --version", "wrangler dev",
		"firebase emulators:start", "gcloud run services list", "gcloud config set project p", "az account show",
		"ansible-playbook site.yml --check", "ansible-playbook --syntax-check site.yml", "ansible-playbook site.yml --list-hosts",
		"aws s3 ls", "aws s3 cp s3://b/x nuevo", "aws s3 cp a s3://b/a --dryrun", "aws ec2 describe-instances", "aws sts get-caller-identity",
		"gh release list", "gh release view v1", "gh api repos/o/r", "gh api -X GET search/issues -f q=x", "gh pr list", "npx tsc", "npm run deploy", "yarn add vercel",
		"ssh host", "ssh host ls -la /srv", "ssh host 'cat x | grep a | tail -5'", "ssh host df -h", "ssh host 'sudo journalctl -u a'",
		"ssh host 'systemctl status nginx'", "ssh host docker ps", "ssh host 'kubectl get pods 2>&1'", "ssh host 'ls > /dev/null'",
		"ssh -N -L 80:x:80 host",
		"scp host:/srv/a .", "rsync -a host:/srv/ ./srv", "rsync -an dist/ host:/var/www", "rsync -a src/ dst/",
		"./deploy.sh", "./terraform.sh apply", "bash deploy.sh", "sh ./deploy.sh --prod", "echo terraform apply",
		"git commit -m 'kubectl apply'",
	)
}
