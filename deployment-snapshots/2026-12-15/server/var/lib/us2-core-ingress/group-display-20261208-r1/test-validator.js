
const valid = e=>Array.isArray(e)?e.every(e=>null!==e&&"object"==typeof e&&"string"==typeof e.group&&""!==e.group.trim()&&"string"==typeof e.name):null!==e&&"object"==typeof e&&Object.entries(e).every(e=>{let[t,a]=e;return""!==t.trim()&&"string"==typeof a});
for (const input of [[{group:"alpha",name:"A"}],{"alpha":"A"},[],{}]) {
  if (!valid(input)) throw Error("Valid format rejected");
}
for (const input of [null,"x",[{group:"alpha",name:1}],[{group:"",name:"A"}],{"alpha":1}]) {
  if (valid(input)) throw Error("Invalid format accepted");
}
console.log("VALIDATOR_TESTS_PASS");
