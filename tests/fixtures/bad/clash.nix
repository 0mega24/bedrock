# expect: demo.resources.terraform_data.a is also made by the typed options
{
  demo = {
    items.a.value = "one";
    resources.terraform_data.a.input = "raw";
  };
}
